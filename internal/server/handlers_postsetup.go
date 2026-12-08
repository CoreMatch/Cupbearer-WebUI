package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
	"github.com/gin-gonic/gin"
)

// 本文件实现「开荒后设置」的服务端总览（规格
// knowledge/0009-armorial-first-run.md §Post-setup settings）：
//
//	POST /api/postsetup/overview  当前实例的服务清单、待处理事项、
//	                              访问与托管、凭据与近期运行。
//
// 打开页面只发生读取（规格：Opening the page performs reads only）：
// 复用只读的预览/选择解析与落盘的操作记录，绝不写盘、不启动进程、不生成
// 凭据。编辑走实例范围草稿并复用同一 diff 预览（前端接线，见 §编辑）。

// PostSetupOverview 汇总当前实例的开荒后设置视图数据。
func (h *Handler) PostSetupOverview(c *gin.Context) {
	var input settings.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid post-setup overview payload",
			"code":    codeInvalidSettingsRequest,
			"error":   err.Error(),
		})
		return
	}
	mode, err := input.NormalizedMode()
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	// 只读解析：选择集合 + 预览计划。任一失败按设置域错误翻译。
	selection, err := settings.ResolveSelection(input)
	if err != nil {
		writeSettingsError(c, err)
		return
	}
	plan, err := settings.Preview(input)
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	// 实例范围内的操作：根清单/源根匹配的落盘记录。
	h.operationsMu.Lock()
	store := h.operationsStore()
	all, storeErr := store.Load()
	h.operationsMu.Unlock()
	recent := []models.PostSetupRun{}
	pendingFromRuns := []models.PostSetupPendingItem{}
	if storeErr == nil {
		for _, op := range all {
			if !opMatchesInstance(op, input) {
				continue
			}
			recent = append(recent, postSetupRun(op))
			pendingFromRuns = append(pendingFromRuns, pendingItemsFromRun(op)...)
		}
		sortRunsDesc(recent)
	}

	overview := &models.PostSetupOverview{
		Instance: models.PostSetupInstance{
			Mode:             mode,
			RootManifestPath: strings.TrimSpace(input.RootManifestPath),
			SourceRoot:       strings.TrimSpace(input.SourceRoot),
		},
		Services:     postSetupServices(selection.Selections),
		Sites:        postSetupSites(plan, selection.Selections),
		Credentials:  postSetupCredentials(plan),
		Runs:         recent,
		PendingItems: mergePending(pendingFromRuns, plan, selection),
		Note: models.Msg("postsetup_note_readonly",
			"打开本页面只发生读取；编辑会开启实例范围草稿并复用开荒时的同一 diff 预览。", nil),
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "post-setup overview computed (read-only)",
		"data":    overview,
	})
}

// opMatchesInstance 判断操作是否属于当前实例（按清单上下文）。
// 任一侧缺失匹配键时按“无法确认归属”排除，避免跨实例误显示。
func opMatchesInstance(op models.Operation, req settings.Request) bool {
	if op.Settings == nil {
		return false
	}
	wantRoot := strings.TrimSpace(req.RootManifestPath)
	wantSource := strings.TrimSpace(req.SourceRoot)
	haveRoot := strings.TrimSpace(op.Settings.RootManifestPath)
	haveSource := strings.TrimSpace(op.Settings.SourceRoot)
	if wantRoot != "" && haveRoot != "" {
		return wantRoot == haveRoot
	}
	if wantSource != "" && haveSource != "" {
		return wantSource == haveSource
	}
	return false
}

// postSetupRun 把落盘操作折叠成「运行与恢复」的一行。
func postSetupRun(op models.Operation) models.PostSetupRun {
	failed := []string{}
	for _, step := range op.RunSteps {
		if step.Status == models.RunStepFailed {
			failed = append(failed, step.Name)
		}
	}
	points := op.RollbackPoints
	if points == nil {
		points = []models.RollbackPoint{}
	}
	return models.PostSetupRun{
		OperationID:    op.ID,
		Kind:           op.Kind,
		Mode:           op.Mode,
		Status:         op.Status,
		UpdatedAt:      op.UpdatedAt.Format(time.RFC3339),
		FailedSteps:    failed,
		RollbackPoints: points,
		Interrupted:    op.Status == models.OperationStatusFailed || (len(failed) > 0 && op.Status != models.OperationStatusCompleted),
	}
}

// pendingItemsFromRun 从操作记录派生可行动事项（缺口 / 待验证 / 中断运行）。
func pendingItemsFromRun(op models.Operation) []models.PostSetupPendingItem {
	items := []models.PostSetupPendingItem{}
	for _, gap := range op.AdoptionGaps {
		items = append(items, models.PostSetupPendingItem{
			Kind:        "missing_component",
			Title:       missingHandlerTitle(gap.Project),
			Detail:      gap.Reason.Ref(),
			OperationID: op.ID,
			Remedy:      "complete_draft",
		})
	}
	if op.Receipt != nil {
		if op.Receipt.HostingOwner == models.HostingExternal && !op.Receipt.HomepageVerified {
			items = append(items, models.PostSetupPendingItem{
				Kind:        "homepage_pending",
				Title:       models.Msg("postsetup_title_homepage_pending", "外部托管首页待验证", nil),
				Detail:      models.Plain(op.Receipt.HomepageVerifyNote).Ref(),
				OperationID: op.ID,
				Remedy:      "verify_homepage",
			})
		}
		for _, gap := range op.Receipt.MissingComponents {
			// 回执里的缺口与操作级缺口去重（同 project 只报一次）。
			duplicate := false
			for _, existing := range items {
				if existing.Kind == "missing_component" && pendingItemNamesProject(existing, gap.Project) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				items = append(items, models.PostSetupPendingItem{
					Kind:        "missing_component",
					Title:       missingHandlerTitle(gap.Project),
					Detail:      gap.Reason.Ref(),
					OperationID: op.ID,
					Remedy:      "complete_draft",
				})
			}
		}
	}
	if len(postSetupRun(op).FailedSteps) > 0 {
		items = append(items, models.PostSetupPendingItem{
			Kind:  "interrupted_run",
			Title: models.Msg("postsetup_title_interrupted_run", "有中断的运行停在失败检查点", nil),
			Detail: models.Msg(
				"postsetup_detail_interrupted_resume",
				fmt.Sprintf("操作 %s 可续跑：重试只重跑失败步骤，已完成步骤与回滚点不变", op.ID),
				map[string]any{"operation": op.ID}).Ref(),
			OperationID: op.ID,
			Remedy:      "ledger_retry",
		})
	}
	return items
}

// missingHandlerTitle 是「缺少 SDK Handler」待处理事项的结构化标题。
func missingHandlerTitle(project string) models.Message {
	return models.Msg("postsetup_title_missing_handler",
		fmt.Sprintf("%s 缺少 SDK Handler（已接管 · 组件待补齐）", project),
		map[string]any{"project": project})
}

// pendingItemNamesProject 判断缺口事项是否指向该项目（按键或回退文本）。
func pendingItemNamesProject(item models.PostSetupPendingItem, project string) bool {
	if item.Title.Code == "postsetup_title_missing_handler" {
		if got, ok := item.Title.Params["project"].(string); ok {
			return got == project
		}
	}
	return strings.Contains(item.Title.Text, project)
}

// postSetupServices 从选择集合折叠「服务与依赖」清单。
func postSetupServices(selections []models.ServiceSelection) []models.PostSetupService {
	present := map[string]bool{}
	for _, sel := range selections {
		present[sel.Project] = true
	}
	services := []models.PostSetupService{}
	for _, sel := range selections {
		if sel.External {
			continue
		}
		missing := []string{}
		for _, dep := range sel.DependsOn {
			if !present[dep] {
				missing = append(missing, dep)
			}
		}
		row := models.PostSetupService{
			Project:             sel.Project,
			Version:             sel.Version,
			SDK:                 sel.SDK,
			SDKCapability:       sel.SDKCapability,
			MissingDependencies: missing,
			Locked:              sel.Locked,
		}
		if sel.SDKCapability == models.SDKCapabilityUnknown {
			// 能力未知（无 webui_sdk 事实）：诚实标注，等待补齐。
			row.Health = "unknown"
		}
		services = append(services, row)
	}
	return services
}

// postSetupSites 从预览字段与选择集合折叠「访问与托管」清单。
func postSetupSites(plan *models.PreviewPlan, selections []models.ServiceSelection) []models.PostSetupSite {
	sites := []models.PostSetupSite{}
	hosting := map[string]models.HostingOwner{}
	publicURL := map[string]string{}
	staticRoot := map[string]string{}
	for _, field := range plan.Fields {
		parts := strings.SplitN(field.Path, ".", 2)
		if len(parts) != 2 {
			continue
		}
		project, leaf := parts[0], parts[1]
		switch leaf {
		case "hosting":
			hosting[project] = models.HostingOwner(field.Value)
		case "public_url":
			publicURL[project] = field.Value
		}
	}
	seen := map[string]bool{}
	for _, sel := range selections {
		if sel.External || seen[sel.Project] {
			continue
		}
		seen[sel.Project] = true
		owner := hosting[sel.Project]
		if owner == "" {
			owner = models.HostingNone
		}
		sites = append(sites, models.PostSetupSite{
			Project:    sel.Project,
			PublicURL:  publicURL[sel.Project],
			Hosting:    owner,
			StaticRoot: staticRoot[sel.Project],
		})
	}
	return sites
}

// postSetupCredentials 从预览的密字段折叠「凭据与授权」清单（只给字段名）。
func postSetupCredentials(plan *models.PreviewPlan) []models.PostSetupCredential {
	creds := []models.PostSetupCredential{}
	for _, change := range plan.Changes {
		if !change.Secret {
			continue
		}
		kind := "secret"
		lower := strings.ToLower(change.Field)
		switch {
		case strings.Contains(lower, "password"):
			kind = "database_account"
		case strings.Contains(lower, "token"), strings.Contains(lower, "secret"), strings.Contains(lower, "key"):
			kind = "client_credential"
		}
		creds = append(creds, models.PostSetupCredential{
			Field:            change.Field,
			Kind:             kind,
			AssignedServices: change.AffectedClients,
		})
	}
	return creds
}

// mergePending 合并运行派生事项与计划缺口、阻断项，按标题去重排序。
func mergePending(fromRuns []models.PostSetupPendingItem, plan *models.PreviewPlan, selection *settings.SelectionResult) []models.PostSetupPendingItem {
	items := append([]models.PostSetupPendingItem{}, fromRuns...)
	for _, gap := range plan.AdoptionGaps {
		duplicate := false
		for _, existing := range items {
			if existing.Kind == "missing_component" && pendingItemNamesProject(existing, gap.Project) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			items = append(items, models.PostSetupPendingItem{
				Kind:   "missing_component",
				Title:  missingHandlerTitle(gap.Project),
				Detail: gap.Reason.Ref(),
				Remedy: "complete_draft",
			})
		}
	}
	for _, blocker := range plan.Blockers {
		items = append(items, models.PostSetupPendingItem{
			Kind:   "blocker",
			Title:  models.Msg("postsetup_title_blocker", "存在未解决的阻断项", nil),
			Detail: blocker.Ref(),
			Remedy: "edit_settings",
		})
	}
	// 按 (kind,title,operation) 稳定去重后排序，保证跨浏览器一致。
	seen := map[string]bool{}
	deduped := []models.PostSetupPendingItem{}
	for _, item := range items {
		key := item.Kind + "\x00" + item.Title.Code + "\x00" + item.Title.Text + "\x00" + item.OperationID
		if !seen[key] {
			seen[key] = true
			deduped = append(deduped, item)
		}
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Kind != deduped[j].Kind {
			return deduped[i].Kind < deduped[j].Kind
		}
		if deduped[i].Title.Code != deduped[j].Title.Code {
			return deduped[i].Title.Code < deduped[j].Title.Code
		}
		return deduped[i].Title.Text < deduped[j].Title.Text
	})
	return deduped
}

func sortRunsDesc(runs []models.PostSetupRun) {
	sort.SliceStable(runs, func(i, j int) bool {
		return runs[i].UpdatedAt > runs[j].UpdatedAt
	})
}
