// 本文件覆盖服务选择解析：依赖闭包、锁定项、SDK 能力事实与外部依赖。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Service selection：
//   - 解析所选服务清单版本的必需依赖传递闭包；
//   - Core（hrpauth）与 Armorial WebUI 在新部署与整实例恢复中勾选并锁定；
//   - 可选依赖需要显式选择；
//   - 外部依赖（MySQL/Redis 等）列出连接或供应要求；
//   - 声明 WebUI SDK 的服务自动纳入并锁定 ha-webui-sdkhandler；
//   - 未知能力必须在应用前解决；空选择不得扩展为整个目录。
package settings_test

import (
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
)

// resolveSelection 用夹具解析一次服务选择。
func resolveSelection(t *testing.T, fixture *fixture, selected []string) *settings.SelectionResult {
	t.Helper()
	result, err := settings.ResolveSelection(settings.Request{
		Mode:             settings.ModeBareMetal,
		RootManifestPath: fixture.manifest,
		SourceRoot:       fixture.dir,
		SelectedProjects: selected,
	})
	if err != nil {
		t.Fatalf("resolve selection failed: %v", err)
	}
	return result
}

// TestSelectionResolvesDependencyClosure 必需依赖的传递闭包必须被纳入。
func TestSelectionResolvesDependencyClosure(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"skin-service"})

	// skin-service → hrpauth（必需）→ hrpauth-yggdrasil-api（必需）。
	for _, project := range []string{"skin-service", "hrpauth", "hrpauth-yggdrasil-api"} {
		selection := findSelection(t, result, project)
		if !selection.Required {
			t.Errorf("服务 %s 应属于必需依赖闭包", project)
		}
		if selection.Version == "" {
			t.Errorf("服务 %s 的快照缺少版本", project)
		}
		if selection.Digest == "" {
			t.Errorf("服务 %s 的快照缺少内容摘要", project)
		}
	}
}

// TestSelectionLocksCoreAndWebUI Core 与 Armorial WebUI 必须被勾选并锁定。
func TestSelectionLocksCoreAndWebUI(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"skin-service"})

	core := findSelection(t, result, settings.CoreProjectID)
	if !core.Locked {
		t.Errorf("Core（%s）应被锁定", settings.CoreProjectID)
	}
	if core.LockReason == nil {
		t.Errorf("Core 的锁定原因不应为空")
	}

	webui := findSelection(t, result, settings.ArmorialWebUIProjectID)
	if !webui.Locked {
		t.Errorf("Armorial WebUI（%s）应被锁定", settings.ArmorialWebUIProjectID)
	}
	if webui.LockReason == nil {
		t.Errorf("Armorial WebUI 的锁定原因不应为空")
	}
}

// TestSelectionLocksSDKHandler 声明 SDK 的服务自动纳入并锁定 SDK Handler。
func TestSelectionLocksSDKHandler(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"skin-service"})

	handler := findSelection(t, result, settings.SDKHandlerProjectID)
	if !handler.Locked {
		t.Errorf("声明 SDK 的服务应自动锁定 %s", settings.SDKHandlerProjectID)
	}
	if handler.LockReason == nil {
		t.Errorf("SDK Handler 的锁定原因不应为空")
	}
	if !containsText(models.MessageText(handler.LockReason), "skin-service") {
		t.Errorf("SDK Handler 的锁定原因应说明是哪个服务引起的：%+v", handler.LockReason)
	}
	skin := findSelection(t, result, "skin-service")
	if skin.SDKCapability != models.SDKCapabilityDeclared {
		t.Errorf("skin-service 的 SDK 能力 = %q，期望 declared", skin.SDKCapability)
	}
	if skin.SDK != "ha-webui-skin-sdk" {
		t.Errorf("skin-service 的 SDK 身份 = %q，期望清单声明的身份", skin.SDK)
	}
}

// TestSelectionReleasesSDKHandler 没有声明 SDK 的服务时不得锁定 SDK Handler。
func TestSelectionReleasesSDKHandler(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"hrpauth"})
	for _, selection := range result.Selections {
		if selection.Project == settings.SDKHandlerProjectID {
			t.Errorf("没有服务声明 SDK 时不应纳入 %s", settings.SDKHandlerProjectID)
		}
	}
	// 清单显式声明"无 SDK"的服务是已验证的 SDK-free 发布，不是能力未知。
	core := findSelection(t, result, settings.CoreProjectID)
	if core.SDKCapability != models.SDKCapabilityFree {
		t.Errorf("Core 的 SDK 能力 = %q，期望 sdk_free", core.SDKCapability)
	}
	if hasBlocker(result.Blockers, "SDK") {
		t.Errorf("已验证的 SDK-free 发布不应产生能力未知阻断项：%v", result.Blockers)
	}
}

// TestSelectionBlocksUnknownSDKCapability 未知能力必须在应用前解决。
func TestSelectionBlocksUnknownSDKCapability(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"legacy-service"})

	if !hasBlocker(result.Blockers, "legacy-service") {
		t.Errorf("SDK 能力未知应产生阻断项，实际：%v", result.Blockers)
	}
	if !hasBlocker(result.Blockers, "SDK") {
		t.Errorf("阻断项应说明是 SDK 能力问题，实际：%v", result.Blockers)
	}
	legacy := findSelection(t, result, "legacy-service")
	if legacy.SDKCapability != models.SDKCapabilityUnknown {
		t.Errorf("legacy-service 的 SDK 能力 = %q，期望 unknown", legacy.SDKCapability)
	}
}

// TestSelectionRequiresExplicitOptionalDependency 可选依赖需要显式选择。
func TestSelectionRequiresExplicitOptionalDependency(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"skin-service"})

	if !hasBlocker(result.Blockers, "theme-service") {
		t.Errorf("未显式选择的可选依赖应产生阻断项，实际：%v", result.Blockers)
	}
}

// TestSelectionListsExternalDependencies 外部依赖单列并说明供应要求。
func TestSelectionListsExternalDependencies(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, []string{"hrpauth"})

	mysql := findSelection(t, result, "mysql")
	if !mysql.External {
		t.Errorf("mysql 应标记为外部依赖")
	}
	if mysql.ExternalRequirement == "" {
		t.Errorf("外部依赖应说明连接或供应要求")
	}
}

// TestEmptySelectionDoesNotExpandToCatalog 空选择不得扩展为整个目录。
func TestEmptySelectionDoesNotExpandToCatalog(t *testing.T) {
	fixture := newFixture(t)

	result := resolveSelection(t, fixture, nil)

	for _, selection := range result.Selections {
		switch selection.Project {
		case settings.CoreProjectID, settings.ArmorialWebUIProjectID, "hrpauth-yggdrasil-api", "mysql":
		default:
			t.Errorf("空选择不应扩展到 %s", selection.Project)
		}
	}
	if len(result.Selections) == 0 {
		t.Errorf("空选择仍应带上被规格锁定的 Core 与 Armorial WebUI")
	}
}

// containsText 判断文本是否包含子串。
func containsText(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}
