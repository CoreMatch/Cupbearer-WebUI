package cupbearer

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 静态站点面代理方法（契约 cupbearer-webui 1.4.0 `/api/orchestration/sites*`，
// 上游 ha-cupbearer 1.23.0 `/api/v1/deploy/sites*`）。
//
// 凭据边界：只读清单/详情不带凭据；adopt/retire/apply/certificate/rollback/
// verify 注入 X-Deploy-Token；approve 注入独立的操作员凭据
// X-Operator-Token（cupbearer.operator_token，服务端保管）。
//
// 证书上传专用通道：请求体以流式转发（调用方直接传浏览器请求体），
// 本层不缓冲、不落盘、不记 body；出站 client 禁跟随重定向、无任何自动
// 重试——私钥绝不能被重放到第二个目的地。

// SetOperatorToken 配置站点批准的操作员凭据。凭据只存在于服务端，
// 仅用于出站请求头，绝不出现在任何日志或响应中。
func (c *Client) SetOperatorToken(token string) {
	c.operatorToken = strings.TrimSpace(token)
}

// OperatorTokenConfigured 报告是否已配置操作员凭据（只暴露布尔状态；
// 服务端动作门控与 UI 控件门控共用同一判定）。
func (c *Client) OperatorTokenConfigured() bool {
	return c.operatorToken != ""
}

// SitesRaw 透传只读站点清单（owned/foreign/absent/retired）。
func (c *Client) SitesRaw(ctx context.Context) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/sites", nil, false)
}

// SiteDetailRaw 透传单站点详情（desired/observed/diff/releases/TLS 公共
// 元数据/rollback 候选/blockers/待批准计划/执行记录）。
func (c *Client) SiteDetailRaw(ctx context.Context, site string) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/deploy/sites/"+url.PathEscape(site), nil, false)
}

// SiteAdoptRaw 推导采纳计划（只读比对 + 待批准计划，绝不直接采纳）。
func (c *Client) SiteAdoptRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/adopt", body, true)
}

// SiteRetireRaw 推导退役计划（身份/依赖校验 + 恢复集，绝不直接移除）。
func (c *Client) SiteRetireRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/retire", body, true)
}

// SiteApplyRaw 应用已批准计划：上游 202 返回执行记录本身。
func (c *Client) SiteApplyRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/apply", body, true)
}

// SiteRollbackRaw 回滚到既有已验证状态：上游 202 返回执行记录本身。
func (c *Client) SiteRollbackRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/rollback", body, true)
}

// SiteVerifyRaw 运行声明探针（固定目标地址 + 正确 Host/SNI）。
func (c *Client) SiteVerifyRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	return c.doRaw(ctx, http.MethodPost, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/verify", body, true)
}

// SiteApproveRaw 操作员批准待执行计划：注入 X-Operator-Token（不是部署
// 凭据；部署凭据/CI 自动化永远不能满足批准边界）。
func (c *Client) SiteApproveRaw(ctx context.Context, site string, body any) (json.RawMessage, *UpstreamError) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	return c.doSitePOST(ctx, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/approve",
		bytes.NewReader(data), int64(len(data)), true)
}

// SiteCertificateRaw 流式转发证书安装请求体（cert_pem/key_pem JSON）。
// body 直接来自浏览器请求（已被调用方限长），本层不 ReadAll、不解析、
// 不落盘；contentLength < 0 表示长度未知（分块传输），由上游继续限长。
func (c *Client) SiteCertificateRaw(ctx context.Context, site string, body io.Reader, contentLength int64) (json.RawMessage, *UpstreamError) {
	return c.doSitePOST(ctx, "/api/v1/deploy/sites/"+url.PathEscape(site)+"/certificate", body, contentLength, false)
}

// doSitePOST 是站点批准/证书上传的专用出站：单次请求、禁重定向、无重试。
// operator=true 注入 X-Operator-Token，否则注入 X-Deploy-Token；两者都
// fail-closed。请求日志只记 method/path/status/code 元数据，绝不记 body。
func (c *Client) doSitePOST(ctx context.Context, path string, body io.Reader, contentLength int64, operator bool) (json.RawMessage, *UpstreamError) {
	if operator && !c.OperatorTokenConfigured() {
		return nil, &UpstreamError{Transport: true, Code: "operator_token_missing",
			Message: "operator token is not configured on this Cupbearer-WebUI"}
	}
	if !operator && !c.TokenConfigured() {
		return nil, &UpstreamError{Transport: true, Message: "deploy token is not configured on this Cupbearer-WebUI"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, body)
	if err != nil {
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	if contentLength >= 0 {
		req.ContentLength = contentLength
	}
	if operator {
		req.Header.Set("X-Operator-Token", c.operatorToken)
	} else {
		req.Header.Set("X-Deploy-Token", c.token)
	}
	// 禁跟随重定向：带凭据/私钥的请求体绝不能被自动重放到第二个地址；
	// Go 默认不重试非幂等 POST，这里也不加任何重试逻辑。
	httpClient := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		c.record(http.MethodPost, path, 0, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	defer resp.Body.Close()
	// 3xx 一律按失败处理：绝不跟随重定向，也不把重定向状态回给浏览器。
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		c.record(http.MethodPost, path, resp.StatusCode, "", false)
		return nil, &UpstreamError{Transport: true, Message: "cupbearer redirect refused (credentials are never replayed)"}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		c.record(http.MethodPost, path, resp.StatusCode, "", false)
		return nil, &UpstreamError{Transport: true, Message: err.Error()}
	}
	code, message, ok := parseEnvelope(raw)
	c.record(http.MethodPost, path, resp.StatusCode, code, ok && resp.StatusCode < http.StatusBadRequest)
	if resp.StatusCode >= http.StatusBadRequest {
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		uerr := &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
		var envelope struct {
			Data          json.RawMessage `json:"data"`
			MessageCode   string          `json:"message_code"`
			MessageParams map[string]any  `json:"message_params"`
			Params        map[string]any  `json:"params"`
		}
		if json.Unmarshal(raw, &envelope) == nil {
			uerr.Data = envelope.Data
			uerr.MessageCode = envelope.MessageCode
			uerr.MessageParams = envelope.MessageParams
			uerr.Params = envelope.Params
		}
		return nil, uerr
	}
	if !ok {
		return nil, &UpstreamError{Status: resp.StatusCode, Code: code, Message: message}
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data == nil {
		return nil, &UpstreamError{Transport: true, Message: "cupbearer response missing data field"}
	}
	return envelope.Data, nil
}
