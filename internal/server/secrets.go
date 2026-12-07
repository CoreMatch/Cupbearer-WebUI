package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// 本文件是规格 knowledge/0009-armorial-first-run.md §Credentials and
// configuration 的密钥脱敏层：浏览器的持久草稿、公共 WebUI 资产、运行日志、
// 计划（plan）与状态（status）响应都不得携带密钥明文。
//
// 两道防线：
//  1) redactSecrets —— 作用在发往浏览器的响应体上：键名命中敏感词的字符串值
//     换成不透明引用 "opaque:<sha256 前 8 位>"，嵌套对象与数组递归处理。
//  2) redactDraft —— 作用在落盘前的草稿上：命中敏感词的字段整体换成掩码
//     占位 "***"，服务端也不留明文。
//
// 边界：脱敏只作用于出站响应，绝不碰服务端出站请求——部署凭据仍由
// internal/cupbearer/client.go 注入 X-Deploy-Token，不经这里。

// sensitiveKeyParts 是敏感键名片段（大小写不敏感）。键名命中任一片段即视为
// 凭据字段：password / secret / token / api_key / key。
var sensitiveKeyParts = []string{"password", "secret", "token", "api_key", "key"}

// draftMaskValue 是草稿里的掩码占位：只表示"这里曾经是凭据"，不含任何
// 明文派生信息。
const draftMaskValue = "***"

// isSensitiveKey 判断键名是否命中敏感词（大小写不敏感）。
func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(lower, part) {
			return true
		}
	}
	return false
}

// opaqueReference 返回不透明引用：opaque:<sha256 前 8 位>。
// 同一明文总得到同一引用，便于前后端对照而不暴露明文本身。
func opaqueReference(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "opaque:" + hex.EncodeToString(sum[:])[:8]
}

// isOpaqueReference 判断值已经是本层的不透明引用。
//
// 上游的计划里已经带"不透明密钥引用"（规格 §Credentials：Record an opaque
// secret reference in the plan）。二次掩码会破坏引用与真实凭据的对应关系，
// 因此已经是引用的值原样保留。
func isOpaqueReference(value string) bool {
	const prefix = "opaque:"
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	suffix := value[len(prefix):]
	if len(suffix) != 8 {
		return false
	}
	for _, symbol := range suffix {
		switch {
		case symbol >= '0' && symbol <= '9':
		case symbol >= 'a' && symbol <= 'f':
		default:
			return false
		}
	}
	return true
}

// redactSecrets 把响应体里的凭据明文替换成不透明引用。
//
// 非 JSON 或无法完整解析的输入原样返回（不吞掉上游内容）。只替换字符串与
// 数字值：布尔与 null 不承载密钥，原样保留。
func redactSecrets(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var buf bytes.Buffer
	if err := writeRedacted(decoder, &buf, false); err != nil {
		return raw
	}
	if _, err := decoder.Token(); err != io.EOF {
		// 尾部还有内容：不是单个 JSON 值，原样返回。
		return raw
	}
	return json.RawMessage(buf.Bytes())
}

// writeRedacted 递归写出一个 JSON 值，敏感上下文里的字符串/数字换成引用。
// sensitive 为真表示当前处在敏感键名之下（其下的所有值都要处理）。
func writeRedacted(decoder *json.Decoder, out *bytes.Buffer, sensitive bool) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}

	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			out.WriteByte('{')
			first := true
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return fmt.Errorf("unexpected object key %v", keyToken)
				}
				if !first {
					out.WriteByte(',')
				}
				first = false
				encodedKey, err := json.Marshal(key)
				if err != nil {
					return err
				}
				out.Write(encodedKey)
				out.WriteByte(':')
				if err := writeRedacted(decoder, out, sensitive || isSensitiveKey(key)); err != nil {
					return err
				}
			}
			if _, err := decoder.Token(); err != nil { // 消费 '}'
				return err
			}
			out.WriteByte('}')
		case '[':
			out.WriteByte('[')
			first := true
			for decoder.More() {
				if !first {
					out.WriteByte(',')
				}
				first = false
				if err := writeRedacted(decoder, out, sensitive); err != nil {
					return err
				}
			}
			if _, err := decoder.Token(); err != nil { // 消费 ']'
				return err
			}
			out.WriteByte(']')
		default:
			return fmt.Errorf("unexpected delimiter %v", value)
		}
	case string:
		text := value
		if sensitive && !isOpaqueReference(text) {
			text = opaqueReference(text)
		}
		encoded, err := json.Marshal(text)
		if err != nil {
			return err
		}
		out.Write(encoded)
	case json.Number:
		text := value.String()
		if sensitive {
			text = opaqueReference(text)
		}
		out.WriteString(text)
	case bool:
		if value {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case nil:
		out.WriteString("null")
	default:
		return fmt.Errorf("unsupported token %T", token)
	}
	return nil
}

// redactDraft 净化草稿：命中敏感键名的字段整体换成掩码占位，其余原样保留。
// 递归处理嵌套对象与数组。
func redactDraft(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(typed))
		for key, item := range typed {
			if isSensitiveKey(key) {
				cleaned[key] = draftMaskValue
				continue
			}
			cleaned[key] = redactDraft(item)
		}
		return cleaned
	case []any:
		cleaned := make([]any, 0, len(typed))
		for _, item := range typed {
			cleaned = append(cleaned, redactDraft(item))
		}
		return cleaned
	default:
		return value
	}
}

// redactDraftMap 净化草稿映射（模型里的草稿类型是 map[string]any）。
func redactDraftMap(draft map[string]any) map[string]any {
	if draft == nil {
		return nil
	}
	cleaned, _ := redactDraft(draft).(map[string]any)
	return cleaned
}
