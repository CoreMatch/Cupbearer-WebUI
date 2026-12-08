package settings

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"Cupbearer-WebUI/internal/models"
	"github.com/goccy/go-yaml"
)

// Apply 重新计算预览并比对修订号，然后写入变更。
//
// 规格 §One settings form：应用前必须重新校验输入；源配置变化会让预览失效。
// 规格 §Adopt：零变更计划只写清单，不动运行中的进程。
//
// 本函数绝不启动/停止进程、不写数据库、不生成凭据：
// 它只把预览里已审查的字段定点写回服务声明的配置文件。
func Apply(req Request) (*models.ApplyResult, error) {
	if strings.TrimSpace(req.PreviewRevision) == "" {
		return nil, &InvalidInputError{
			Code:    "settings_apply_revision_required",
			Message: "preview_revision 不能为空：应用请求必须回带预览修订号"}
	}
	built, err := buildPlan(req)
	if err != nil {
		return nil, err
	}
	if built.public.Revision != req.PreviewRevision {
		return nil, &StalePreviewError{
			Message:  "预览已失效：输入或源配置已变化，请重新预览后再应用",
			Expected: req.PreviewRevision,
			Actual:   built.public.Revision,
		}
	}
	if len(built.public.Blockers) > 0 {
		return nil, &BlockedError{
			Message:  "预览仍有未解决的阻断项，不能应用",
			Blockers: built.public.Blockers,
		}
	}
	if len(built.writes) == 0 {
		// 零变更计划：只写清单，不动运行中的进程，也不写任何文件。
		return &models.ApplyResult{
			OperationID:   req.OperationID,
			Applied:       false,
			InventoryOnly: true,
			WrittenFiles:  []string{},
			AdoptionGaps:  built.public.AdoptionGaps,
		}, nil
	}
	for _, write := range built.writes {
		if !withinAllowedRoots(write.path, allowedRootsOf(built)) {
			return nil, &InvalidInputError{
				Code:    "settings_write_outside_allowed_roots",
				Params:  map[string]any{"path": write.path},
				Message: fmt.Sprintf("拒绝写入允许根之外的文件: %s", write.path),
			}
		}
	}
	written, err := writePlan(built.writes)
	if err != nil {
		return nil, err
	}
	return &models.ApplyResult{
		OperationID:    req.OperationID,
		Applied:        true,
		WrittenFiles:   written,
		PendingActions: pendingActions(built),
		AdoptionGaps:   built.public.AdoptionGaps,
	}, nil
}

// allowedRootsOf 汇总所有允许写入的根。
func allowedRootsOf(built *plan) []string {
	roots := []string{}
	for _, ctx := range built.contexts {
		roots = append(roots, ctx.allowedRoots...)
	}
	return roots
}

// pendingActions 列出需要操作员或主管器完成的动作。
// 本流程不触碰运行中的进程，reload/restart 一律作为待办交给操作员。
func pendingActions(built *plan) []models.Message {
	actions := []models.Message{}
	for _, reload := range built.public.Reloads {
		actions = append(actions, models.Msg(
			"settings_action_reload_component",
			fmt.Sprintf("需要 reload/restart：%s（本次应用不触碰运行中的进程）", reload),
			map[string]any{"component": reload}))
	}
	for _, ctx := range built.contexts {
		changed := false
		for _, field := range ctx.fields {
			if field.Changed {
				changed = true
				break
			}
		}
		if !changed {
			continue
		}
		if ctx.entry.hostingOf() == models.HostingExternal {
			actions = append(actions, models.Msg(
				"settings_action_external_hosting_manual_reload",
				fmt.Sprintf("服务 %s 由外部托管，需要操作员手工确认 reload", ctx.entry.Project),
				map[string]any{"project": ctx.entry.Project}))
		}
	}
	sort.Slice(actions, func(i, j int) bool {
		if actions[i].Code != actions[j].Code {
			return actions[i].Code < actions[j].Code
		}
		return actions[i].Text < actions[j].Text
	})
	return actions
}

// writePlan 把定点改写写回配置文件：保留无关键与未设可选字段。
func writePlan(writes []writeOp) ([]string, error) {
	byPath := map[string][]writeOp{}
	for _, write := range writes {
		byPath[write.path] = append(byPath[write.path], write)
	}
	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	written := []string{}
	for _, path := range paths {
		document := map[string]any{}
		mode := os.FileMode(0o600) // 新建的配置文件可能带凭据，默认只对属主可读。
		data, err := os.ReadFile(path)
		if err == nil {
			if info, statErr := os.Stat(path); statErr == nil {
				mode = info.Mode().Perm()
			}
			if len(bytes.TrimSpace(data)) > 0 {
				if err := yaml.Unmarshal(data, &document); err != nil {
					return nil, fmt.Errorf("解析目标配置 %s 失败: %w", path, err)
				}
			}
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取目标配置 %s 失败: %w", path, err)
		}
		if document == nil {
			document = map[string]any{}
		}
		for _, write := range byPath[path] {
			setNestedValue(document, write.key, write.value)
		}
		encoded, err := yaml.Marshal(document)
		if err != nil {
			return nil, fmt.Errorf("序列化目标配置 %s 失败: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("创建目标目录 %s 失败: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, encoded, mode); err != nil {
			return nil, fmt.Errorf("写入目标配置 %s 失败: %w", path, err)
		}
		written = append(written, path)
	}
	return written, nil
}

// setNestedValue 定点改写配置里的一个键：只动目标键，其余键原样保留。
func setNestedValue(document map[string]any, fieldPath, value string) {
	parts := strings.Split(fieldPath, ".")
	current := document
	for index := 0; index < len(parts)-1; index++ {
		part := parts[index]
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	last := parts[len(parts)-1]
	current[last] = coerceValue(current[last], value)
}

// coerceValue 尽量保留原值类型：端口等数值字段不会被写成字符串。
func coerceValue(old any, value string) any {
	switch old.(type) {
	case int, int32, int64, uint, uint64:
		if number, err := strconv.Atoi(value); err == nil {
			return number
		}
	case float32, float64:
		if number, err := strconv.ParseFloat(value, 64); err == nil {
			return number
		}
	case bool:
		if flag, err := strconv.ParseBool(value); err == nil {
			return flag
		}
	}
	return value
}
