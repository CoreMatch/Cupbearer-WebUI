// 本文件覆盖规格 knowledge/0009-armorial-first-run.md
// §Adoption gaps and external handoffs 的选择与预览行为：
//   - 采纳一个 SDK 提供方但 Handler 缺席：登记缺口而非阻断，也不注入合成条目；
//   - 采纳时缺失的必需依赖同样登记为缺口；全新部署保持原语义；
//   - 外部托管静态站的发布根必须已存在且非空，否则预览阻断；
//   - 补齐部署草稿预选缺失组件与其必需依赖闭包。
package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
)

// TestAdoptRecordsMissingSDKHandlerAsGap SDK Handler 缺席时的采纳：
// 缺口被登记，集合里不再出现合成条目。
func TestAdoptRecordsMissingSDKHandlerAsGap(t *testing.T) {
	fixture := newFixture(t)

	req := fixture.request(settings.ModeAdopt, []string{"skin-service"}, nil)
	result, err := settings.ResolveSelection(req)
	if err != nil {
		t.Fatalf("resolve selection failed: %v", err)
	}
	if containsBlocker(result.Blockers, settings.SDKHandlerProjectID) {
		t.Errorf("采纳缺少 Handler 不应再阻断，得到: %v", result.Blockers)
	}
	found := false
	for _, gap := range result.Gaps {
		if gap.Project == settings.SDKHandlerProjectID {
			found = true
		}
	}
	if !found {
		t.Fatalf("应登记缺少 SDK Handler 的缺口，得到: %+v", result.Gaps)
	}
	for _, selection := range result.Selections {
		if selection.Project == settings.SDKHandlerProjectID && selection.Digest == "" && selection.Version == "" {
			t.Errorf("adopt 不应把合成（无法落盘）的 SDK Handler 注入集合")
		}
	}
}

// TestAdoptRecordsMissingRequiredDependencyAsGap 观察到的安装缺少必需依赖时，
// 采纳登记缺口；同一输入在全新部署下仍是阻断项。
func TestAdoptRecordsMissingRequiredDependencyAsGap(t *testing.T) {
	fixture := newFixture(t)
	// 删掉 core：skin 的必需依赖 hrpauth 解析不到。
	if err := os.RemoveAll(filepath.Join(fixture.dir, "core")); err != nil {
		t.Fatalf("remove core fixture: %v", err)
	}

	adopt := fixture.request(settings.ModeAdopt, []string{"skin-service"}, nil)
	result, err := settings.ResolveSelection(adopt)
	if err != nil {
		t.Fatalf("adopt resolve failed: %v", err)
	}
	gapFound := false
	for _, gap := range result.Gaps {
		if gap.Project == settings.CoreProjectID {
			gapFound = true
		}
	}
	if !gapFound {
		t.Errorf("采纳应把缺失的必需依赖 %s 登记为缺口，得到: %+v", settings.CoreProjectID, result.Gaps)
	}
	if containsBlocker(result.Blockers, "无法解析") {
		t.Errorf("采纳分支不该再因该依赖阻断，得到: %v", result.Blockers)
	}

	bare := fixture.request(settings.ModeBareMetal, []string{"skin-service"}, nil)
	bareResult, err := settings.ResolveSelection(bare)
	if err != nil {
		t.Fatalf("baremetal resolve failed: %v", err)
	}
	blocked := false
	for _, blocker := range bareResult.Blockers {
		if strings.Contains(blocker.Text, settings.CoreProjectID) {
			blocked = true
		}
	}
	if !blocked {
		t.Errorf("全新部署仍须把缺失的必需依赖视为阻断项，得到: %v", bareResult.Blockers)
	}
	if len(bareResult.Gaps) != 0 {
		t.Errorf("全新部署不应产生接管缺口，得到: %+v", bareResult.Gaps)
	}
}

// TestPreviewBlocksEmptyExternalStaticRoot 外部托管静态站：发布根不存在或
// 为空时预览阻断；出现文件后阻断消失。
func TestPreviewBlocksEmptyExternalStaticRoot(t *testing.T) {
	fixture := newFixture(t)
	if err := os.RemoveAll(filepath.Join(fixture.dir, "webui", "dist")); err != nil {
		t.Fatalf("remove dist: %v", err)
	}

	plan, err := settings.Preview(fixture.request(settings.ModeBareMetal, []string{"webui"}, nil))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}
	if !containsBlocker(plan.Blockers, "静态发布根") {
		t.Fatalf("webui 的 ./dist 不存在时应阻断静态发布，得到: %v", plan.Blockers)
	}

	dist := filepath.Join(fixture.dir, "webui", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}
	writeFile(t, filepath.Join(dist, "index.html"), "<html>ok</html>")

	plan, err = settings.Preview(fixture.request(settings.ModeBareMetal, []string{"webui"}, nil))
	if err != nil {
		t.Fatalf("preview after publish failed: %v", err)
	}
	if containsBlocker(plan.Blockers, "静态发布根") {
		t.Errorf("静态文件已发布后不应再阻断，得到: %v", plan.Blockers)
	}
}

// TestCompleteDraftPreselectsMissingComponent 补齐部署草稿：预选缺失组件与
// 其必需依赖闭包，并如实列出目录里仍解析不到的组件。
func TestCompleteDraftPreselectsMissingComponent(t *testing.T) {
	fixture := newFixture(t)

	req := fixture.request(settings.ModeAdopt, []string{"skin-service"}, nil)
	result, err := settings.CompleteDraft(req, []string{settings.SDKHandlerProjectID})
	if err != nil {
		t.Fatalf("complete draft failed: %v", err)
	}
	if !contains(result.Projects, settings.SDKHandlerProjectID) {
		t.Errorf("草稿应预选缺失的 SDK Handler，得到: %v", result.Projects)
	}
	if !contains(result.Added, settings.SDKHandlerProjectID) {
		t.Errorf("SDK Handler 应记为新增项，得到: %v", result.Added)
	}
	if !contains(result.StillMissing, settings.SDKHandlerProjectID) {
		t.Errorf("目录里仍没有 Handler 清单，必须如实列出: %v", result.StillMissing)
	}
	// skin → hrpauth → yggdrasil 的闭包保持完整。
	for _, project := range []string{"skin-service", settings.CoreProjectID, "hrpauth-yggdrasil-api"} {
		if !contains(result.Projects, project) {
			t.Errorf("草稿集合缺少 %s，得到: %v", project, result.Projects)
		}
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func containsBlocker(blockers []models.Message, needle string) bool {
	for _, blocker := range blockers {
		if strings.Contains(blocker.Text, needle) {
			return true
		}
	}
	return false
}
