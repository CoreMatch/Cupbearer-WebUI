package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"Cupbearer-WebUI/internal/models"
)

// writeOp 是一次待写入的定点改写（明文只留在包内）。
type writeOp struct {
	// path 是目标配置文件。
	path string
	// key 是配置文件里的键路径。
	key string
	// value 是生效值。
	value string
	// secret 标记这是凭据字段。
	secret bool
	// field 是服务内字段路径。
	field string
}

// plan 是预览的内部结果：公开部分 + 待写入的定点改写。
type plan struct {
	// public 是返回给调用方的预览计划。
	public *models.PreviewPlan
	// writes 是待写入的定点改写（零变更时为空）。
	writes []writeOp
	// contexts 是各服务的解析上下文。
	contexts []*serviceContext
}

// Preview 解析输入并给出预览计划（不写任何文件）。
//
// 规格 §One settings form：预览呈现生效值及其来源、变更文件、受影响消费方与
// 所需 reload；§Import, adoption and restore：预览期间不得有钩子、服务启动、
// 数据库写入或凭据生成。
func Preview(req Request) (*models.PreviewPlan, error) {
	built, err := buildPlan(req)
	if err != nil {
		return nil, err
	}
	return built.public, nil
}

// buildPlan 组装预览计划。
func buildPlan(req Request) (*plan, error) {
	mode, err := req.NormalizedMode()
	if err != nil {
		return nil, err
	}
	edits, err := parseEdits(req.Edits)
	if err != nil {
		return nil, err
	}
	cat, err := buildCatalog(req)
	if err != nil {
		return nil, err
	}
	selection := resolveSelection(cat, req.SelectedProjects, mode)

	blockers := []models.Message{}
	blockers = append(blockers, selection.blockers...)

	fields := []models.ResolvedField{}
	contexts := []*serviceContext{}
	files := []fileDigest{}

	// 预览修订号绑定全部被审查的输入：根实例清单、每个服务的开发者清单、
	// 以及每个被读取的源配置文件。规格 §One settings form：应用前必须重新校验输入。
	if cat.rootDigest != "" {
		files = append(files, fileDigest{path: cat.rootPath, digest: cat.rootDigest})
	}
	for _, entry := range selection.entries {
		if entry.ManifestPath != "" && entry.Digest != "" {
			files = append(files, fileDigest{path: entry.ManifestPath, digest: strings.TrimPrefix(entry.Digest, "sha256:")})
		}
	}

	for _, entry := range selection.entries {
		ctx, err := newServiceContext(entry, cat.root, mode, cat.sourceRoot)
		if err != nil {
			return nil, err
		}
		resolveFields(ctx, mode, edits)
		contexts = append(contexts, ctx)
		for _, field := range ctx.fields {
			fields = append(fields, field.ResolvedField)
		}
		files = append(files, ctx.sourceConfig.digestEntry())
		if ctx.config.path != ctx.sourceConfig.path {
			files = append(files, ctx.config.digestEntry())
		}
	}

	// 只有必填字段未解析出取值才算阻断项（规格 §One settings form）。
	blockers = append(blockers, unresolvedBlockers(contexts)...)

	changes, writes, changeBlockers := collectChanges(contexts, mode)
	blockers = append(blockers, changeBlockers...)

	// 外部托管的静态站：发布根必须已存在且非空，否则在预览阶段就阻断
	// （规格 §Adoption gaps：静态文件已发布 是独立于首页验证的一项结果）。
	blockers = append(blockers, staticPublicationBlockers(selection.entries)...)

	consumers, reloads := collectImpacts(contexts)

	selected := []string{}
	for _, entry := range selection.entries {
		selected = append(selected, entry.Project)
	}
	revision := computeRevision(mode, req.RootManifestPath, req.SourceRoot, selected, req.Edits, files)

	public := &models.PreviewPlan{
		Revision:     revision,
		Fields:       fields,
		Changes:      changes,
		Consumers:    consumers,
		Reloads:      reloads,
		Blockers:     blockers,
		AdoptionGaps: selection.gaps,
		Selections:   selection.selections,
	}
	if public.Changes == nil {
		public.Changes = []models.PlanFileChange{}
	}
	if public.Consumers == nil {
		public.Consumers = []string{}
	}
	if public.Reloads == nil {
		public.Reloads = []string{}
	}
	if public.Blockers == nil {
		public.Blockers = []models.Message{}
	}
	if public.Selections == nil {
		public.Selections = []models.ServiceSelection{}
	}
	return &plan{public: public, writes: writes, contexts: contexts}, nil
}

// digestEntry 返回该配置文件的摘要条目（文件不存在时返回空）。
func (c configDoc) digestEntry() fileDigest {
	if !c.exists || c.path == "" {
		return fileDigest{}
	}
	return fileDigest{path: c.path, digest: c.digest}
}

// collectChanges 计算文件级变更与待写入的定点改写。
func collectChanges(contexts []*serviceContext, mode string) ([]models.PlanFileChange, []writeOp, []models.Message) {
	changes := []models.PlanFileChange{}
	writes := []writeOp{}
	blockers := []models.Message{}
	destinations := map[string]string{}

	for _, ctx := range contexts {
		changed := false
		for _, field := range ctx.fields {
			if !field.Changed {
				continue
			}
			changed = true
		}
		if !changed {
			continue
		}
		if ctx.targetPath == "" {
			blockers = append(blockers, models.Msg(
				"settings_change_no_writable_target",
				fmt.Sprintf("服务 %s 有字段变更但没有可写目标：根实例清单未给出 install_dir，也没有可用的导入根", ctx.entry.Project),
				map[string]any{"project": ctx.entry.Project}))
			continue
		}
		if !withinAllowedRoots(ctx.targetPath, ctx.allowedRoots) {
			blockers = append(blockers, models.Msg(
				"settings_change_target_outside_roots",
				fmt.Sprintf("服务 %s 的目标配置文件 %s 不在允许写入的根（install_dir / source_root）之下", ctx.entry.Project, ctx.targetPath),
				map[string]any{"project": ctx.entry.Project, "path": ctx.targetPath}))
			continue
		}
		// 恢复/全新部署不得就地改写备份里的源配置：目标是部署目录，不是备份材料。
		if mode != ModeAdopt && ctx.targetPath == ctx.sourceConfig.path {
			blockers = append(blockers, models.Msg(
				"settings_change_target_is_backup",
				fmt.Sprintf("服务 %s 的目标配置文件与源（备份）配置相同（%s），拒绝直接改写备份", ctx.entry.Project, ctx.targetPath),
				map[string]any{"project": ctx.entry.Project, "path": ctx.targetPath}))
			continue
		}
		if owner, ok := destinations[ctx.targetPath]; ok {
			blockers = append(blockers, models.Msg(
				"settings_duplicate_target_file",
				fmt.Sprintf("重复的目标配置文件 %s（服务 %s 与 %s）", ctx.targetPath, owner, ctx.entry.Project),
				map[string]any{"path": ctx.targetPath, "project_a": owner, "project_b": ctx.entry.Project}))
			continue
		}
		destinations[ctx.targetPath] = ctx.entry.Project

		for _, field := range ctx.fields {
			if !field.Changed || field.ConfigKey == "" {
				continue
			}
			change := models.PlanFileChange{
				Path:   ctx.targetPath,
				Field:  field.ConfigKey,
				Secret: field.Secret,
			}
			if field.Secret {
				// 密字段只给掩码标记：明文新旧值都不进计划。
				change.Rotation = field.HasInherited
				change.AffectedClients = affectedClients(contexts, ctx)
			} else {
				change.OldValue = field.Inherited
				change.NewValue = field.Effective
			}
			changes = append(changes, change)
			writes = append(writes, writeOp{
				path:   ctx.targetPath,
				key:    field.ConfigKey,
				value:  field.Effective,
				secret: field.Secret,
				field:  field.FieldPath,
			})
		}
	}
	return changes, writes, blockers
}

// staticPublicationBlockers 检查外部托管的静态站发布根：目录必须存在且非空。
// 规格 §Adoption gaps：静态文件已发布 是回执里独立时间戳的一项结果；
// 面板不发布文件，但预览阶段可以核实发布根的现实状态，避免把空目录交接出去。
func staticPublicationBlockers(entries []*serviceEntry) []models.Message {
	blockers := []models.Message{}
	for _, entry := range entries {
		if entry.Manifest == nil {
			continue
		}
		if entry.hostingOf() != models.HostingExternal || !entry.isStatic() {
			continue
		}
		root := strings.TrimSpace(entry.Manifest.StaticAssets)
		if root == "" {
			continue
		}
		if !filepath.IsAbs(root) {
			root = filepath.Join(entry.SourceDir, filepath.FromSlash(root))
		}
		root = filepath.Clean(root)
		dir, err := os.Open(root)
		if err != nil {
			blockers = append(blockers, models.Msg(
				"settings_static_root_unreadable",
				fmt.Sprintf("服务 %s 的外部托管静态发布根 %s 不可读：%v（先完成静态文件发布，再应用）", entry.Project, root, err),
				map[string]any{"project": entry.Project, "root": root, "error": err.Error()}))
			continue
		}
		names, readErr := dir.Readdirnames(2)
		dir.Close()
		if readErr != nil && len(names) == 0 {
			blockers = append(blockers, models.Msg(
				"settings_static_root_list_failed",
				fmt.Sprintf("服务 %s 的外部托管静态发布根 %s 无法读取内容：%v", entry.Project, root, readErr),
				map[string]any{"project": entry.Project, "root": root, "error": readErr.Error()}))
			continue
		}
		if len(names) == 0 {
			blockers = append(blockers, models.Msg(
				"settings_static_root_empty",
				fmt.Sprintf("服务 %s 的外部托管静态发布根 %s 为空：静态文件尚未发布，先发布再应用", entry.Project, root),
				map[string]any{"project": entry.Project, "root": root}))
		}
	}
	sort.Slice(blockers, func(i, j int) bool {
		if blockers[i].Code != blockers[j].Code {
			return blockers[i].Code < blockers[j].Code
		}
		return blockers[i].Text < blockers[j].Text
	})
	return blockers
}

// unresolvedBlockers 列出必填字段未解析出取值的阻断项。
func unresolvedBlockers(contexts []*serviceContext) []models.Message {
	blockers := []models.Message{}
	for _, ctx := range contexts {
		for _, field := range ctx.fields {
			if !field.Required {
				continue
			}
			if field.Source != models.SourceUnresolved {
				continue
			}
			blockers = append(blockers, models.Msg(
				"settings_required_field_unresolved",
				fmt.Sprintf("服务 %s 的必填字段 %s 未解析出取值", ctx.entry.Project, field.FieldPath),
				map[string]any{"project": ctx.entry.Project, "field": field.FieldPath}))
		}
	}
	return blockers
}

// affectedClients 列出受某个凭据轮换影响的消费方身份。
func affectedClients(contexts []*serviceContext, ctx *serviceContext) []string {
	clients := []string{ctx.entry.Project}
	for _, other := range contexts {
		if other.entry.Project == ctx.entry.Project {
			continue
		}
		if dependsOn(other.entry, ctx.entry.Project) {
			clients = append(clients, other.entry.Project)
		}
	}
	sort.Strings(clients)
	return clients
}

// dependsOn 判断服务是否声明依赖另一个项目。
func dependsOn(entry *serviceEntry, project string) bool {
	if entry == nil || entry.Manifest == nil {
		return false
	}
	for _, dep := range entry.Manifest.DependsOn {
		if strings.TrimSpace(dep.Project) == project {
			return true
		}
	}
	return false
}

// withinAllowedRoots 判断目标路径是否位于允许写入的根之下。
func withinAllowedRoots(path string, roots []string) bool {
	for _, root := range roots {
		if isWithinRoot(path, root) {
			return true
		}
	}
	return false
}

// collectImpacts 计算受影响消费方与需要 reload/restart 的组件。
func collectImpacts(contexts []*serviceContext) ([]string, []string) {
	consumers := map[string]bool{}
	reloads := map[string]bool{}

	for _, ctx := range contexts {
		portChanged := false
		publicURLChanged := false
		hostingChanged := false
		changed := false
		for _, field := range ctx.fields {
			if !field.Changed {
				continue
			}
			changed = true
			switch {
			case strings.HasPrefix(field.FieldPath, "ports."):
				portChanged = true
			case field.FieldPath == "public_url":
				publicURLChanged = true
			case field.FieldPath == "hosting":
				hostingChanged = true
			}
		}
		if !changed {
			continue
		}
		project := ctx.entry.Project
		consumers[project+":config"] = true
		reloads[project+":restart"] = true

		if portChanged {
			consumers[project+":health-check"] = true
			for _, other := range contexts {
				if other.entry.Project == project {
					continue
				}
				if dependsOn(other.entry, project) {
					consumers[other.entry.Project+":peer-url"] = true
				}
			}
		}
		if publicURLChanged {
			consumers[project+":public-url"] = true
			consumers["public_webui_config"] = true
			consumers["oauth_issuer"] = true
			consumers["oauth_callback_origin"] = true
		}
		if hostingChanged {
			owner := ctx.entry.hostingOf()
			if owner != models.HostingNone && owner != models.HostingExternal {
				reloads[string(owner)+":reload"] = true
				consumers[string(owner)+":site"] = true
			}
		}
	}
	return sortedSet(consumers), sortedSet(reloads)
}

// sortedSet 把集合转成排序后的切片。
func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
