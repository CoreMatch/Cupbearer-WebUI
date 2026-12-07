// 本文件覆盖预览计划：修订号稳定性、源配置变化失效、变更/消费方/reload 呈现，
// 以及"预览期间不写盘"。
//
// 规格依据 knowledge/0009-armorial-first-run.md：
//   - §One settings form：预览呈现生效值及其来源、变更文件、受影响消费方与所需 reload；
//   - §Import, adoption and restore：源配置变化让预览失效；预览期间不写盘。
package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
)

// TestRevisionIsStable 同一份输入两次预览必须给出同一个修订号。
func TestRevisionIsStable(t *testing.T) {
	fixture := newFixture(t)

	first, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("first preview failed: %v", err)
	}
	second, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("second preview failed: %v", err)
	}
	if first.Revision == "" {
		t.Fatalf("预览必须给出修订号")
	}
	if first.Revision != second.Revision {
		t.Errorf("同一份输入两次预览的修订号不同：%q vs %q", first.Revision, second.Revision)
	}
}

// TestRevisionChangesWithSourceConfig 源配置内容变化必须让预览失效。
func TestRevisionChangesWithSourceConfig(t *testing.T) {
	fixture := newFixture(t)

	before, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	// 改写源服务配置：预览必须失效。
	configPath := filepath.Join(fixture.dir, "core", "config.yaml")
	writeFile(t, configPath, serviceConfigs["core"]+"extra:\n  key: value\n")

	after, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("preview after source change failed: %v", err)
	}
	if before.Revision == after.Revision {
		t.Errorf("源配置内容变化后修订号应变化（仍是 %q）", after.Revision)
	}
}

// TestRevisionChangesWithEdits 操作员编辑必须进入修订号。
func TestRevisionChangesWithEdits(t *testing.T) {
	fixture := newFixture(t)

	before, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}
	after, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"public_url": "https://edited.example.org"},
	}))
	if err != nil {
		t.Fatalf("preview with edits failed: %v", err)
	}
	if before.Revision == after.Revision {
		t.Errorf("操作员编辑后修订号应变化（仍是 %q）", after.Revision)
	}
}

// TestPreviewListsChangesConsumersAndReloads 预览必须给出变更、消费方与 reload。
func TestPreviewListsChangesConsumersAndReloads(t *testing.T) {
	fixture := newFixture(t)

	plan, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"ports.http": "9778"},
	}))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	if len(plan.Changes) != 1 {
		t.Fatalf("变更数量 = %d，期望 1：%+v", len(plan.Changes), plan.Changes)
	}
	change := plan.Changes[0]
	if change.OldValue != "8778" {
		t.Errorf("变更 old_value = %q，期望继承值 8778", change.OldValue)
	}
	if change.NewValue != "9778" {
		t.Errorf("变更 new_value = %q，期望 9778", change.NewValue)
	}
	if change.Path != filepath.Join(fixture.installRoot, "core", "config.yaml") {
		t.Errorf("变更目标 = %q，期望安装目录下的配置文件", change.Path)
	}

	if !hasItem(plan.Consumers, "hrpauth:health-check") {
		t.Errorf("端口变更应列出健康检查消费方：%v", plan.Consumers)
	}
	if !hasItem(plan.Consumers, "hrpauth-yggdrasil-api:peer-url") {
		t.Errorf("端口变更应列出对端 URL 消费方：%v", plan.Consumers)
	}
	if !hasItem(plan.Reloads, "hrpauth:restart") {
		t.Errorf("端口变更应列出需要重启的组件：%v", plan.Reloads)
	}
	if len(plan.Selections) == 0 {
		t.Errorf("预览必须带上服务集合快照")
	}
}

// TestPreviewDoesNotWriteToDisk 预览期间不得写任何文件。
func TestPreviewDoesNotWriteToDisk(t *testing.T) {
	fixture := newFixture(t)

	_, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"ports.http": "9778"},
	}))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	if _, err := os.Stat(fixture.installRoot); !os.IsNotExist(err) {
		t.Errorf("预览不应创建安装目录（stat 错误：%v）", err)
	}
}

// TestAdoptReadsLiveConfiguration 采纳读现装配置，恢复读源（备份）配置。
func TestAdoptReadsLiveConfiguration(t *testing.T) {
	fixture := newFixture(t)

	// 现装配置里的端口与源配置不同。
	live := filepath.Join(fixture.installRoot, "skin", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(live), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, live, "server:\n  port: 9999\n")

	adopted, err := settings.Preview(fixture.request(settings.ModeAdopt, []string{"skin-service"}, nil))
	if err != nil {
		t.Fatalf("adopt preview failed: %v", err)
	}
	adoptedPort := findField(t, adopted, "skin-service.ports.http")
	if adoptedPort.Source != models.SourceServiceConfig {
		t.Errorf("采纳模式的端口来源 = %q，期望 service_config", adoptedPort.Source)
	}
	if adoptedPort.Value != "9999" {
		t.Errorf("采纳模式的端口 = %q，期望现装配置里的 9999", adoptedPort.Value)
	}

	restored, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"skin-service"}, nil))
	if err != nil {
		t.Fatalf("restore preview failed: %v", err)
	}
	restoredPort := findField(t, restored, "skin-service.ports.http")
	if restoredPort.Value != "2780" {
		t.Errorf("恢复模式的端口 = %q，期望源配置里的 2780", restoredPort.Value)
	}
}

// TestPreviewPlanKeepsUnrelatedKeys 未编辑的字段不受影响。
func TestPreviewPlanKeepsUnrelatedKeys(t *testing.T) {
	fixture := newFixture(t)

	plan, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"ports.http": "9778"},
	}))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	// 只改端口时，其他继承字段保持继承值与来源。
	host := findField(t, plan, "hrpauth.config.database.host")
	if host.Value != "127.0.0.1" || host.Source != models.SourceServiceConfig {
		t.Errorf("未编辑的字段应保持继承值与来源：%+v", host)
	}
	publicURL := findField(t, plan, "hrpauth.public_url")
	if publicURL.Value != "https://core.example.org" || publicURL.Source != models.SourceManifestOverride {
		t.Errorf("未编辑的字段应保持继承值与来源：%+v", publicURL)
	}
}
