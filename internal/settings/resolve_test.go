// 本文件是开荒设置域的测试夹具与字段优先级引擎测试。
//
// 覆盖规格 knowledge/0009-armorial-first-run.md：
//   - §One settings form：四级字段优先级、密字段掩码、必填字段阻断；
//   - §Service selection：依赖闭包、锁定项、SDK 事实与 SDK Handler 自动纳入；
//   - §Import, adoption and restore：预览修订号随源配置变化而失效。
package settings_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
)

// fixture 是一次开荒输入的临时目录。
type fixture struct {
	// dir 是导入根。
	dir string
	// manifest 是根实例清单路径。
	manifest string
	// installRoot 是安装根（根实例清单的 install_dir 都在其下）。
	installRoot string
}

// serviceManifests 是夹具里的服务清单。
var serviceManifests = map[string]string{
	"core": `manifest_version: 1
kind: service
project: hrpauth
display_name: Armorial Core
service_version: "1.2.0"
facts:
  ports:
    - name: http
      port: 2778
    - name: grpc
      port: 2779
  depends_on:
    - project: hrpauth-yggdrasil-api
      kind: required
  external:
    - project: mysql
      kind: database
      requirement: 需要可访问的 MySQL 8 实例与账号
  config:
    - path: config.yaml
      template_version: "1"
  webui_sdk: {}
`,
	"yggdrasil": `manifest_version: 1
kind: service
project: hrpauth-yggdrasil-api
display_name: Yggdrasil API
service_version: "0.9.0"
facts:
  ports:
    - name: http
      port: 2770
  depends_on:
    - project: hrpauth
      kind: required
  config:
    - path: config.yaml
  webui_sdk: {}
`,
	"webui": `manifest_version: 1
kind: service
project: armorial-webui
display_name: Armorial WebUI
service_version: "0.3.0"
static_assets: ./dist
facts:
  config:
    - path: config.yaml
  webui_sdk: {}
`,
	"skin": `manifest_version: 1
kind: service
project: skin-service
display_name: Skin Service
service_version: "2.1.0"
facts:
  ports:
    - name: http
      port: 2780
  depends_on:
    - project: hrpauth
      kind: required
    - project: theme-service
      kind: optional
  config:
    - path: config.yaml
  webui_sdk:
    identity: ha-webui-skin-sdk
`,
	// legacy 故意不声明 webui_sdk：能力未知，必须在应用前解决。
	"legacy": `manifest_version: 1
kind: service
project: legacy-service
display_name: Legacy Service
service_version: "0.1.0"
facts:
  ports:
    - name: http
      port: 2790
  config:
    - path: config.yaml
`,
}

// serviceConfigs 是夹具里的服务配置。
var serviceConfigs = map[string]string{
	"core": `server:
  port: 2778
public_url: https://legacy-core.example.org
database:
  host: 127.0.0.1
  name: hrpa
  password: legacy-secret-value
`,
	"yggdrasil": `server:
  port: 2770
`,
	"webui": `runtime:
  base_url: https://core.example.org
`,
	"skin": `server:
  port: 2780
`,
	"legacy": `server:
  port: 2790
`,
}

// newFixture 造一份完整的开荒输入：根实例清单 + 五个服务目录。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	installRoot := filepath.Join(dir, "install")

	for name, manifest := range serviceManifests {
		serviceDir := filepath.Join(dir, name)
		if err := os.MkdirAll(serviceDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", serviceDir, err)
		}
		writeFile(t, filepath.Join(serviceDir, "deploy-manifest.yaml"), manifest)
		writeFile(t, filepath.Join(serviceDir, "config.yaml"), serviceConfigs[name])
	}
	// webui 的外部托管静态发布根默认已发布（规格 §Adoption gaps：
	// 空发布根要在预览阶段阻断，测试里单独构造该场景）。
	writeFile(t, filepath.Join(dir, "webui", "dist", "index.html"), "<html>armorial</html>")

	instance := `manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: core
    install_dir: ` + filepath.Join(installRoot, "core") + `
    ports:
      http: 8778
    public_url: https://core.example.org
    hosting: caddy
  - path: yggdrasil
    install_dir: ` + filepath.Join(installRoot, "yggdrasil") + `
  - path: webui
    install_dir: ` + filepath.Join(installRoot, "webui") + `
    public_url: https://armorial.example.org
    hosting: external
  - path: skin
    install_dir: ` + filepath.Join(installRoot, "skin") + `
`
	manifestPath := filepath.Join(dir, "instance-manifest.yaml")
	writeFile(t, manifestPath, instance)

	return &fixture{dir: dir, manifest: manifestPath, installRoot: installRoot}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// request 造一份预览/应用请求。
func (f *fixture) request(mode string, selected []string, edits map[string]map[string]string) settings.Request {
	req := settings.Request{
		Mode:             mode,
		RootManifestPath: f.manifest,
		SourceRoot:       f.dir,
		SelectedProjects: selected,
	}
	if edits != nil {
		encoded, err := json.Marshal(edits)
		if err != nil {
			panic(err)
		}
		req.Edits = encoded
	}
	return req
}

// findField 按字段路径取字段。
func findField(t *testing.T, plan *models.PreviewPlan, path string) models.ResolvedField {
	t.Helper()
	for _, field := range plan.Fields {
		if field.Path == path {
			return field
		}
	}
	t.Fatalf("字段 %q 不在预览计划里（现有字段：%v）", path, fieldPaths(plan))
	return models.ResolvedField{}
}

func fieldPaths(plan *models.PreviewPlan) []string {
	out := []string{}
	for _, field := range plan.Fields {
		out = append(out, field.Path)
	}
	return out
}

// findSelection 按项目 ID 取服务快照条目。
func findSelection(t *testing.T, result *settings.SelectionResult, project string) models.ServiceSelection {
	t.Helper()
	for _, selection := range result.Selections {
		if selection.Project == project {
			return selection
		}
	}
	t.Fatalf("服务 %q 不在选择集合里", project)
	return models.ServiceSelection{}
}

func hasBlocker(blockers []models.Message, needle string) bool {
	for _, blocker := range blockers {
		if strings.Contains(blocker.Text, needle) {
			return true
		}
	}
	return false
}

// hasItem 判断列表里是否含有某一项。
func hasItem(items []string, needle string) bool {
	for _, item := range items {
		if item == needle {
			return true
		}
	}
	return false
}

// TestFieldPriorityLevels 覆盖四级优先级：清单覆盖 / 配置读值 / 声明默认值，
// 以及操作员显式编辑压过清单覆盖。
func TestFieldPriorityLevels(t *testing.T) {
	fixture := newFixture(t)

	plan, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	// ② 根实例清单的显式部署覆盖。
	publicURL := findField(t, plan, "hrpauth.public_url")
	if publicURL.Source != models.SourceManifestOverride {
		t.Errorf("public_url 来源 = %q，期望 manifest_override", publicURL.Source)
	}
	if publicURL.Value != "https://core.example.org" {
		t.Errorf("public_url = %q，期望根实例清单覆盖值", publicURL.Value)
	}
	installDir := findField(t, plan, "hrpauth.install_dir")
	if installDir.Source != models.SourceManifestOverride {
		t.Errorf("install_dir 来源 = %q，期望 manifest_override", installDir.Source)
	}
	httpPort := findField(t, plan, "hrpauth.ports.http")
	if httpPort.Source != models.SourceManifestOverride {
		t.Errorf("ports.http 来源 = %q，期望 manifest_override", httpPort.Source)
	}
	if httpPort.Value != "8778" {
		t.Errorf("ports.http = %q，期望 8778", httpPort.Value)
	}

	// ③ 服务配置读值。
	host := findField(t, plan, "hrpauth.config.database.host")
	if host.Source != models.SourceServiceConfig {
		t.Errorf("database.host 来源 = %q，期望 service_config", host.Source)
	}
	if host.Value != "127.0.0.1" {
		t.Errorf("database.host = %q，期望 127.0.0.1", host.Value)
	}
	peerPort := findField(t, plan, "hrpauth-yggdrasil-api.ports.http")
	if peerPort.Source != models.SourceServiceConfig {
		t.Errorf("yggdrasil ports.http 来源 = %q，期望 service_config", peerPort.Source)
	}
	if peerPort.Value != "2770" {
		t.Errorf("yggdrasil ports.http = %q，期望 2770", peerPort.Value)
	}

	// ④ 声明的默认值（清单 facts 里声明的端口）。
	grpcPort := findField(t, plan, "hrpauth.ports.grpc")
	if grpcPort.Source != models.SourceDeclaredDefault {
		t.Errorf("ports.grpc 来源 = %q，期望 declared_default", grpcPort.Source)
	}
	if grpcPort.Value != "2779" {
		t.Errorf("ports.grpc = %q，期望 2779", grpcPort.Value)
	}

	// ① 操作员显式编辑压过清单覆盖。
	edited, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"public_url": "https://edited.example.org"},
	}))
	if err != nil {
		t.Fatalf("preview with edits failed: %v", err)
	}
	editedURL := findField(t, edited, "hrpauth.public_url")
	if editedURL.Source != models.SourceOperatorEdit {
		t.Errorf("编辑后的 public_url 来源 = %q，期望 operator_edit", editedURL.Source)
	}
	if editedURL.Value != "https://edited.example.org" {
		t.Errorf("编辑后的 public_url = %q，期望操作员输入值", editedURL.Value)
	}
	if editedURL.OldValue != "https://core.example.org" {
		t.Errorf("编辑后的 public_url old_value = %q，期望继承值", editedURL.OldValue)
	}
}

// TestSecretFieldNeverLeaks 密字段只给掩码，明文不出现在预览里。
func TestSecretFieldNeverLeaks(t *testing.T) {
	fixture := newFixture(t)

	plan, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"config.database.password": "rotated-secret"},
	}))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}

	password := findField(t, plan, "hrpauth.config.database.password")
	if !password.Secret {
		t.Fatalf("database.password 应标记为密字段")
	}
	if password.Value != settings.SecretMask {
		t.Errorf("密字段 value = %q，期望掩码 %q", password.Value, settings.SecretMask)
	}
	if password.OldValue != "" {
		t.Errorf("密字段 old_value = %q，期望为空", password.OldValue)
	}

	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("marshal plan: %v", err)
	}
	for _, secret := range []string{"legacy-secret-value", "rotated-secret"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("预览计划里出现了密文明文 %q", secret)
		}
	}

	// 凭据变更只给掩码标记，不给明文新旧值。
	var rotation *models.PlanFileChange
	for index := range plan.Changes {
		if plan.Changes[index].Field == "database.password" {
			rotation = &plan.Changes[index]
		}
	}
	if rotation == nil {
		t.Fatalf("凭据变更没有出现在计划里：%+v", plan.Changes)
	}
	if !rotation.Secret {
		t.Errorf("凭据变更应标记 secret")
	}
	if rotation.OldValue != "" || rotation.NewValue != "" {
		t.Errorf("凭据变更不应带明文新旧值：old=%q new=%q", rotation.OldValue, rotation.NewValue)
	}
	if !rotation.Rotation {
		t.Errorf("既有凭据被替换应标记 rotation")
	}
	if len(rotation.AffectedClients) == 0 {
		t.Errorf("凭据轮换应列出受影响消费方")
	}
}

// TestUnresolvedRequiredFieldBlocks 必填字段没解析出取值才算阻断项。
func TestUnresolvedRequiredFieldBlocks(t *testing.T) {
	fixture := newFixture(t)

	// legacy-service 不在根实例清单里：install_dir 无处可取（必填）。
	plan, err := settings.Preview(fixture.request(settings.ModeRestore, []string{"legacy-service"}, nil))
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}
	if !hasBlocker(plan.Blockers, "legacy-service") {
		t.Errorf("必填字段未解析应产生阻断项，实际：%v", plan.Blockers)
	}
	if !hasBlocker(plan.Blockers, "install_dir") {
		t.Errorf("阻断项应指出字段名，实际：%v", plan.Blockers)
	}

	// public_url 是可选字段：没解析出取值不算阻断项。
	publicURL := findField(t, plan, "legacy-service.public_url")
	if publicURL.Source != models.SourceUnresolved {
		t.Errorf("public_url 来源 = %q，期望 unresolved", publicURL.Source)
	}
	if hasBlocker(plan.Blockers, "public_url") {
		t.Errorf("可选字段未解析不应产生阻断项，实际：%v", plan.Blockers)
	}
}

// TestInvalidModeRejected 非法参数被拒绝。
func TestInvalidModeRejected(t *testing.T) {
	fixture := newFixture(t)

	req := fixture.request("nonsense", []string{"hrpauth"}, nil)
	_, err := settings.Preview(req)
	if err == nil {
		t.Fatalf("非法 mode 应当报错")
	}
	var invalid *settings.InvalidInputError
	if !asInvalid(err, &invalid) {
		t.Fatalf("错误类型 = %T，期望 *settings.InvalidInputError", err)
	}

	missing := settings.Request{Mode: settings.ModeRestore}
	if _, err := settings.Preview(missing); err == nil {
		t.Fatalf("缺少 root_manifest_path / source_root 应当报错")
	}
}

// asInvalid 是 errors.As 的小包装（测试文件不额外导入 errors 也可以用）。
func asInvalid(err error, target **settings.InvalidInputError) bool {
	for err != nil {
		if typed, ok := err.(*settings.InvalidInputError); ok {
			*target = typed
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
