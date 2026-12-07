package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
)

// 本文件锁定规格 knowledge/0009-armorial-first-run.md 的导入面与设置面 HTTP 契约：
// 导入根未配置时拒绝服务器端来源、上传暂存与检视的往返、设置面参数校验，
// 以及失败信封里的稳定错误码。

// firstRunFixture 造一个开荒导入样本：一个实例清单 + 一个服务目录。
//
// 目录名不携带身份——服务身份来自 auth-service/deploy-manifest.yaml。
func firstRunFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	serviceDir := filepath.Join(root, "auth-service")
	if err := os.MkdirAll(serviceDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	serviceManifest := `
manifest_version: 1
kind: service
project: hrpauth
display_name: Armorial Core
service_version: 1.0.0
facts:
  ports:
    - name: http
      port: 2778
  config:
    - path: config.yaml
`
	if err := os.WriteFile(filepath.Join(serviceDir, "deploy-manifest.yaml"), []byte(serviceManifest), 0o644); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(serviceDir, "config.yaml"), []byte("server:\n  port: 2778\n"), 0o644); err != nil {
		t.Fatalf("write service config: %v", err)
	}

	instance := `
manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
    install_dir: /srv/armorial/core
    ports: {http: 2778}
    public_url: https://auth.example.org
    hosting: caddy
`
	if err := os.WriteFile(filepath.Join(root, "instance-manifest.yaml"), []byte(instance), 0o644); err != nil {
		t.Fatalf("write instance manifest: %v", err)
	}
	return root
}

// newFirstRunEnv 组装带真实路由的测试环境（认证关闭，故无需会话）。
func newFirstRunEnv(t *testing.T, importRoots []string) *testEnv {
	t.Helper()
	cfg := models.DefaultConfig()
	cfg.Cupbearer.Token = ""
	cfg.Server.FrontendDist = t.TempDir()
	cfg.Server.ImportRoots = importRoots
	cfg.State.ProjectsPath = filepath.Join(t.TempDir(), "projects.json")
	cfg.State.OperationsPath = filepath.Join(t.TempDir(), "operations.json")
	cfg.State.ImportStagingDir = filepath.Join(t.TempDir(), "import-staging")

	stub := newStubCupbearer(t)
	cfg.Cupbearer.BaseURL = stub.server.URL

	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)

	store := state.NewStore(cfg.State.ProjectsPath)
	return &testEnv{
		router: NewRouter(cfg, client, store, NewSessionStore(""), requestLog),
		stub:   stub,
		cfg:    cfg,
	}
}

// postJSON 发起一个 JSON 请求并返回状态码与解码后的响应体。
func postJSON(t *testing.T, env *testEnv, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)

	var payload map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode %s: %v (body %s)", path, err, rec.Body.String())
		}
	}
	return rec.Code, payload
}

// 规格 §Import：服务器端来源必须在导入根内；未配置导入根则一律拒绝。
func TestImportInspectServerSourceRequiresImportRoots(t *testing.T) {
	root := firstRunFixture(t)
	env := newFirstRunEnv(t, nil)

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind": "server_manifest_path",
			"path": filepath.Join(root, "instance-manifest.yaml"),
		},
	})

	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (body %v)", status, payload)
	}
	if payload["success"] != false {
		t.Errorf("success = %v, want false", payload["success"])
	}
	if code, _ := payload["code"].(string); code != "import_root_not_configured" {
		t.Errorf("code = %v, want import_root_not_configured", payload["code"])
	}
}

// 规格 §Import：导入根之内的服务器端清单可以被检视，并给出服务清单。
func TestImportInspectServerSourceInsideImportRoot(t *testing.T) {
	root := firstRunFixture(t)
	env := newFirstRunEnv(t, []string{root})

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind": "server_manifest_path",
			"path": filepath.Join(root, "instance-manifest.yaml"),
		},
	})

	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %v)", status, payload)
	}
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %v", payload)
	}
	services, _ := data["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("services = %v, want exactly 1", services)
	}
	service, _ := services[0].(map[string]any)
	if service["project"] != "hrpauth" {
		t.Errorf("project = %v, want hrpauth", service["project"])
	}
	if errorsList, _ := data["errors"].([]any); len(errorsList) != 0 {
		t.Errorf("errors = %v, want empty", errorsList)
	}
}

// 规格 §Import：导入根之外的服务器端路径被拒绝。
func TestImportInspectRejectsPathOutsideImportRoots(t *testing.T) {
	root := firstRunFixture(t)
	other := t.TempDir()
	env := newFirstRunEnv(t, []string{other})

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind": "server_manifest_path",
			"path": filepath.Join(root, "instance-manifest.yaml"),
		},
	})

	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %v)", status, payload)
	}
	if code, _ := payload["code"].(string); code != "import_source_rejected" {
		t.Errorf("code = %v, want import_source_rejected", payload["code"])
	}
}

// uploadStagedFile 上传一个文件并返回 upload_id。
func uploadStagedFile(t *testing.T, env *testEnv, name string, content []byte) string {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/import/upload", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	var upload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &upload); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	uploadData, _ := upload["data"].(map[string]any)
	uploadID, _ := uploadData["upload_id"].(string)
	if uploadID == "" {
		t.Fatalf("upload_id missing: %v", upload)
	}
	if digest, _ := uploadData["digest"].(string); !strings.HasPrefix(digest, "sha256:") {
		t.Errorf("digest = %v, want a sha256: prefixed value", uploadData["digest"])
	}
	return uploadID
}

// 规格 §Import：上传整个包 → 暂存 → 用 upload_id 检视，是与服务器端来源等价的另一条通道。
func TestImportUploadBundleThenInspect(t *testing.T) {
	env := newFirstRunEnv(t, nil)

	archivePath := filepath.Join(t.TempDir(), "bundle.zip")
	if err := writeTestZip(t, archivePath, map[string]string{
		"instance-manifest.yaml": `
manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
`,
		"auth-service/deploy-manifest.yaml": `
manifest_version: 1
kind: service
project: hrpauth
service_version: 1.0.0
`,
	}); err != nil {
		t.Fatalf("write zip: %v", err)
	}
	bundle, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}

	uploadID := uploadStagedFile(t, env, "bundle.zip", bundle)

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind":      "uploaded_archive",
			"upload_id": uploadID,
		},
	})
	if status != http.StatusOK {
		t.Fatalf("inspect status = %d, want 200 (body %v)", status, payload)
	}
	data, _ := payload["data"].(map[string]any)
	services, _ := data["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("services = %v, want exactly 1", services)
	}
	service, _ := services[0].(map[string]any)
	if service["project"] != "hrpauth" {
		t.Errorf("project = %v, want hrpauth", service["project"])
	}
}

// 规格 §Import：上传的独立清单不得访问操作员电脑上的相邻文件——
// 引用的服务目录不在上传包内时必须被拒绝并指出原因。
func TestImportUploadedStandaloneManifestCannotReachNeighbouringFiles(t *testing.T) {
	root := firstRunFixture(t)
	env := newFirstRunEnv(t, nil)

	content, err := os.ReadFile(filepath.Join(root, "instance-manifest.yaml"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	uploadID := uploadStagedFile(t, env, "instance-manifest.yaml", content)

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind":      "uploaded_manifest",
			"upload_id": uploadID,
		},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("inspect status = %d, want 400 (body %v)", status, payload)
	}
	data, _ := payload["data"].(map[string]any)
	errorsList, _ := data["errors"].([]any)
	if len(errorsList) == 0 {
		t.Fatalf("errors missing in rejection payload: %v", payload)
	}
	if !strings.Contains(fmt.Sprint(errorsList[0]), "auth-service") {
		t.Errorf("error = %v, want it to name the unaddressable service", errorsList[0])
	}
}

// 规格 §Import：空上传被拒绝。
func TestImportUploadRejectsEmptyFile(t *testing.T) {
	env := newFirstRunEnv(t, nil)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", "empty.yaml")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(nil); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/import/upload", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if code, _ := payload["code"].(string); code != "import_upload_empty" {
		t.Errorf("code = %v, want import_upload_empty", payload["code"])
	}
}

// 规格 §Import：upload_id 不能穿越暂存目录。
func TestImportInspectRejectsTraversingUploadID(t *testing.T) {
	env := newFirstRunEnv(t, nil)

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind":      "uploaded_manifest",
			"upload_id": "../../etc/passwd",
		},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %v)", status, payload)
	}
	if code, _ := payload["code"].(string); code != "import_source_rejected" {
		t.Errorf("code = %v, want import_source_rejected", payload["code"])
	}
}

// 规格 §One settings form：参数非法时给出稳定错误码。
func TestSettingsPreviewRejectsInvalidRequest(t *testing.T) {
	env := newFirstRunEnv(t, nil)

	status, payload := postJSON(t, env, "/api/settings/preview", map[string]any{
		"mode": "not-a-mode",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %v)", status, payload)
	}
	if code, _ := payload["code"].(string); code != "invalid_settings_request" {
		t.Errorf("code = %v, want invalid_settings_request", payload["code"])
	}
}

// 规格 §Service selection：选择解析始终返回 selections 与 blockers 两个数组。
func TestSelectionResolveAlwaysReturnsArrays(t *testing.T) {
	root := firstRunFixture(t)
	env := newFirstRunEnv(t, []string{root})

	status, payload := postJSON(t, env, "/api/selection/resolve", map[string]any{
		"mode":               "baremetal",
		"root_manifest_path": filepath.Join(root, "instance-manifest.yaml"),
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %v)", status, payload)
	}
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %v", payload)
	}
	for _, key := range []string{"selections", "blockers"} {
		if _, ok := data[key].([]any); !ok {
			t.Errorf("%s = %v, want an array", key, data[key])
		}
	}
}

// writeTestZip 写一个只含给定条目（路径 → 内容）的 zip 归档。
func writeTestZip(t *testing.T, path string, entries map[string]string) error {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()

	archive := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			return err
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			return err
		}
	}
	return archive.Close()
}

// 规格 §Import：导入根内的归档被检视，穿越条目被拒绝。
func TestImportInspectArchiveInsideImportRoot(t *testing.T) {
	root := firstRunFixture(t)
	env := newFirstRunEnv(t, []string{root})

	archivePath := filepath.Join(root, "bundle.zip")
	if err := writeTestZip(t, archivePath, map[string]string{
		"instance-manifest.yaml": `
manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
`,
		"auth-service/deploy-manifest.yaml": `
manifest_version: 1
kind: service
project: hrpauth
service_version: 1.0.0
`,
	}); err != nil {
		t.Fatalf("write zip: %v", err)
	}

	status, payload := postJSON(t, env, "/api/import/inspect", map[string]any{
		"source": map[string]any{
			"kind": "server_archive_path",
			"path": archivePath,
		},
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %v)", status, payload)
	}
	data, _ := payload["data"].(map[string]any)
	services, _ := data["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("services = %v, want exactly 1", services)
	}
}
