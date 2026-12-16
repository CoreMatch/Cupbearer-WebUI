package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
)

// --- 静态站点面测试（契约 cupbearer-webui 1.4.0 `/api/orchestration/sites*`） ---
//
// 覆盖提案 cupbearer-static-sites「Required tests」的 Operator experience /
// Certificates 两组：转发保真、操作员权限边界（普通登录/部署权限不能
// adopt/retire/approve）、证书唯一标记串不出现在日志/台账/磁盘/响应、
// 请求体超限拒绝、错误脱敏、重定向不重放。

// sitesStubRequest 是替身上游收到的一次请求（含 body，供保真/隐私断言）。
type sitesStubRequest struct {
	Method        string
	Path          string
	DeployToken   string
	OperatorToken string
	Body          string
}

type sitesStub struct {
	server *httptest.Server
	mu     sync.Mutex
	got    []sitesStubRequest

	deployToken   string
	operatorToken string

	// certStatus/certError 控制证书端点的拒绝行为；certErrorMessage 等
	// 字段可携带敏感标记串，验证代理层脱敏。
	certStatus       int
	certErrorCode    string
	certErrorMessage string
	certErrorExtra   map[string]any
	// certRedirectTo 非空时证书端点回 307 指向该地址（验证不重放）。
	certRedirectTo string
	// approvedDigest 是上游当前待批准计划摘要；approve 携带别的摘要回 409。
	approvedDigest string
	// applyUnapproved 为真时 apply 回 400 site_approval_required。
	applyUnapproved bool
}

func (s *sitesStub) requests() []sitesStubRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sitesStubRequest(nil), s.got...)
}

func (s *sitesStub) record(r *http.Request) string {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.got = append(s.got, sitesStubRequest{
		Method: r.Method, Path: r.URL.Path,
		DeployToken: r.Header.Get("X-Deploy-Token"), OperatorToken: r.Header.Get("X-Operator-Token"),
		Body: string(body),
	})
	s.mu.Unlock()
	return string(body)
}

func newSitesStub(t *testing.T) *sitesStub {
	t.Helper()
	stub := &sitesStub{approvedDigest: "sha256:plan-a"}
	envelope := func(w http.ResponseWriter, status int, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "ok", "data": data})
	}
	fail := func(w http.ResponseWriter, status int, code, message string, extra map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		body := map[string]any{"success": false, "code": code, "message": message}
		for k, v := range extra {
			body[k] = v
		}
		_ = json.NewEncoder(w).Encode(body)
	}
	execution := map[string]any{"id": "exec-1", "state": "running", "kind": "site"}
	detail := map[string]any{
		"service_id": "portal", "content_source": "grail", "ownership": "owned", "state": "healthy",
		"panel_id": 7, "primary_domain": "portal.example.com",
		"approval": map[string]any{"required": true, "approved": false, "plan_digest": "sha256:plan-a"},
		"tls":      map[string]any{"mode": "existing", "cert_ref": "panel:7"},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/deploy/sites", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		envelope(w, 200, map[string]any{"count": 1, "sites": []map[string]any{{
			"service_id": "portal", "content_source": "grail", "ownership": "owned", "state": "healthy",
			"panel_id": 7, "primary_domain": "portal.example.com",
		}}})
	})
	mux.HandleFunc("GET /api/v1/deploy/sites/{site}", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		envelope(w, 200, detail)
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/adopt", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if r.Header.Get("X-Deploy-Token") != stub.deployToken {
			fail(w, 401, "unauthorized", "bad deploy token", nil)
			return
		}
		envelope(w, 200, map[string]any{"plan": map[string]any{"digest": "sha256:plan-a"}})
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/approve", func(w http.ResponseWriter, r *http.Request) {
		body := stub.record(r)
		// 上游批准边界只认操作员凭据；部署凭据/缺凭据一律拒绝。
		if r.Header.Get("X-Operator-Token") != stub.operatorToken || stub.operatorToken == "" {
			fail(w, 403, "forbidden", "operator token required", nil)
			return
		}
		var req struct {
			PlanDigest string `json:"plan_digest"`
		}
		_ = json.Unmarshal([]byte(body), &req)
		if req.PlanDigest != stub.approvedDigest {
			fail(w, 409, "site_plan_stale", "plan changed", map[string]any{
				"params": map[string]any{"current_plan_digest": stub.approvedDigest},
			})
			return
		}
		envelope(w, 200, map[string]any{"required": true, "approved": true, "plan_digest": req.PlanDigest})
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/apply", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if r.Header.Get("X-Deploy-Token") != stub.deployToken {
			fail(w, 401, "unauthorized", "bad deploy token", nil)
			return
		}
		if stub.applyUnapproved {
			fail(w, 400, "site_approval_required", "approval required", nil)
			return
		}
		envelope(w, 202, execution)
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/certificate", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if stub.certRedirectTo != "" {
			w.Header().Set("Location", stub.certRedirectTo)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		if r.Header.Get("X-Deploy-Token") != stub.deployToken {
			fail(w, 401, "unauthorized", "bad deploy token", nil)
			return
		}
		if stub.certStatus != 0 {
			fail(w, stub.certStatus, stub.certErrorCode, stub.certErrorMessage, stub.certErrorExtra)
			return
		}
		// 上游成功响应故意带 key_pem 回显字段：代理层必须脱敏。
		envelope(w, 200, map[string]any{
			"service_id": "portal",
			"tls":        map[string]any{"mode": "uploaded", "cert_ref": "panel:7"},
			"key_pem":    "echoed-by-upstream",
		})
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/rollback", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if r.Header.Get("X-Deploy-Token") != stub.deployToken {
			fail(w, 401, "unauthorized", "bad deploy token", nil)
			return
		}
		envelope(w, 202, execution)
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/retire", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		if r.Header.Get("X-Deploy-Token") != stub.deployToken {
			fail(w, 401, "unauthorized", "bad deploy token", nil)
			return
		}
		envelope(w, 200, map[string]any{"plan": map[string]any{"digest": "sha256:retire-a"}})
	})
	mux.HandleFunc("POST /api/v1/deploy/sites/{site}/verify", func(w http.ResponseWriter, r *http.Request) {
		stub.record(r)
		envelope(w, 200, map[string]any{
			"service_id": "portal", "checked_at": "2026-12-16T00:00:00Z", "pass": true,
			"results": []map[string]any{{"host": "portal.example.com", "path": "/", "expected_status": 200, "actual_status": 200, "content_match": true, "pass": true}},
		})
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

// sitesTestEnv 独立组装路由：需要控制 operator_token 与台账落盘路径。
// 内嵌 testEnv 复用 doJSON/login/decodeData 测试助手。
type sitesTestEnv struct {
	testEnv
	sitesStub     *sitesStub
	requestLog    *RequestLog
	mirrorOpsPath string
	dataDir       string
}

func newSitesTestEnv(t *testing.T, deployToken, operatorToken string) *sitesTestEnv {
	t.Helper()
	stub := newSitesStub(t)
	stub.deployToken = deployToken
	stub.operatorToken = operatorToken

	cfg := models.DefaultConfig()
	cfg.Cupbearer.BaseURL = stub.server.URL
	cfg.Cupbearer.Token = deployToken
	cfg.Cupbearer.OperatorToken = operatorToken
	cfg.Server.FrontendDist = t.TempDir()
	dataDir := t.TempDir()
	cfg.State.ProjectsPath = dataDir + "/projects.json"
	cfg.State.MirrorOpsPath = dataDir + "/mirror-ops.json"

	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetOperatorToken(cfg.Cupbearer.OperatorToken)
	client.SetRecorder(requestLog)
	router := NewRouter(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
	return &sitesTestEnv{
		testEnv:       testEnv{router: router, stub: nil, cfg: cfg},
		sitesStub:     stub,
		requestLog:    requestLog,
		mirrorOpsPath: cfg.State.MirrorOpsPath,
		dataDir:       dataDir,
	}
}

func (e *sitesTestEnv) ledgerBytes(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(e.mirrorOpsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read mirror ops ledger: %v", err)
	}
	return string(raw)
}

// assertNoMarkerAnywhere 断言唯一标记串不出现在请求日志、操作台账和
// 面板数据目录的任何落盘文件里。
func (e *sitesTestEnv) assertNoMarkerAnywhere(t *testing.T, marker string) {
	t.Helper()
	logJSON, _ := json.Marshal(e.requestLog.Entries())
	if strings.Contains(string(logJSON), marker) {
		t.Fatalf("request log leaked marker: %s", logJSON)
	}
	if ledger := e.ledgerBytes(t); strings.Contains(ledger, marker) {
		t.Fatalf("mirror ops ledger leaked marker: %s", ledger)
	}
	err := filepath.WalkDir(e.dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if strings.Contains(string(raw), marker) {
			t.Errorf("marker persisted to disk at %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk data dir: %v", err)
	}
}

// --- 转发保真与能力布尔 ---

func TestSitesListForwardingAndCapability(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")

	// 会话门：未登录一律 401。
	recorder := doJSON(t, &env.testEnv, http.MethodGet, "/api/orchestration/sites", "")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated sites status = %d, want 401", recorder.Code)
	}

	cookie := login(t, &env.testEnv, "deploy-secret")
	recorder = doJSON(t, &env.testEnv, http.MethodGet, "/api/orchestration/sites", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("sites status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["count"] != float64(1) || data["operator_configured"] != true {
		t.Fatalf("sites data = %v", data)
	}
	// 只读清单不带任何凭据出站。
	got := env.sitesStub.requests()
	if len(got) != 1 || got[0].Path != "/api/v1/deploy/sites" || got[0].DeployToken != "" || got[0].OperatorToken != "" {
		t.Fatalf("upstream requests = %+v", got)
	}
	if strings.Contains(recorder.Body.String(), "operator-secret") || strings.Contains(recorder.Body.String(), "deploy-secret") {
		t.Fatal("sites response leaked credentials")
	}

	// 详情透传：审批范围/TLS 公共元数据保留。
	recorder = doJSON(t, &env.testEnv, http.MethodGet, "/api/orchestration/sites/portal", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("site detail status = %d", recorder.Code)
	}
	detail := decodeData(t, recorder)
	approval, _ := detail["approval"].(map[string]any)
	if approval == nil || approval["plan_digest"] != "sha256:plan-a" {
		t.Fatalf("detail approval = %v", detail["approval"])
	}

	// 未配置操作员凭据的实例：能力布尔为 false（UI 控件同源禁用）。
	bare := newSitesTestEnv(t, "deploy-secret", "")
	bareCookie := login(t, &bare.testEnv, "deploy-secret")
	recorder = doJSON(t, &bare.testEnv, http.MethodGet, "/api/orchestration/sites", "", bareCookie)
	if data := decodeData(t, recorder); data["operator_configured"] != false {
		t.Fatalf("operator_configured = %v, want false", data["operator_configured"])
	}
}

// --- 操作员权限边界：普通登录/部署权限不能 adopt/retire/approve ---

func TestSiteOperatorBoundary(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "")
	cookie := login(t, &env.testEnv, "deploy-secret")

	for _, action := range []string{"adopt", "retire", "approve"} {
		body := `{"panel_id":7}`
		if action == "approve" {
			body = `{"plan_digest":"sha256:plan-a"}`
		}
		recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/"+action, body, cookie)
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", action, recorder.Code)
		}
		var envelope struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &envelope)
		if envelope.Code != "operator_token_missing" {
			t.Fatalf("%s code = %q, want operator_token_missing", action, envelope.Code)
		}
	}
	if got := env.sitesStub.requests(); len(got) != 0 {
		t.Fatalf("operator-gated actions must not reach upstream without operator token, got %+v", got)
	}
}

// --- 批准：操作员凭据出站、plan_digest 锁定、409 透传 ---

func TestSiteApproveOperatorTokenAndStalePlan(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	// 缺 plan_digest：本地 400，不出站。
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/approve", `{}`, cookie)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("approve without digest status = %d, want 400", recorder.Code)
	}

	// 正常批准：出站带 X-Operator-Token，不带部署凭据。
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/approve",
		`{"plan_digest":"sha256:plan-a","comment":"looks right"}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("approve status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	got := env.sitesStub.requests()
	last := got[len(got)-1]
	if last.OperatorToken != "operator-secret" || last.DeployToken != "" {
		t.Fatalf("approve headers = %+v", last)
	}
	if !strings.Contains(last.Body, `"comment":"looks right"`) {
		t.Fatalf("approve body = %s", last.Body)
	}
	if strings.Contains(recorder.Body.String(), "operator-secret") {
		t.Fatal("approve response leaked operator token")
	}
	// 台账记操作员动作与计划摘要（元数据）。
	if ledger := env.ledgerBytes(t); !strings.Contains(ledger, "site_approve") || !strings.Contains(ledger, "sha256:plan-a") {
		t.Fatalf("ledger missing approve metadata: %s", ledger)
	}

	// 计划已变：409 site_plan_stale 原样透传（前端据此重渲染再批准）。
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/approve",
		`{"plan_digest":"sha256:outdated"}`, cookie)
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "site_plan_stale") {
		t.Fatalf("stale approve status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

// --- 采纳/退役：身份声明校验与转发 ---

func TestSiteAdoptRetireIdentity(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	// 缺 panel_id：本地 400，绝不分配新 ID、不出站。
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/adopt", `{}`, cookie)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("adopt without panel_id status = %d, want 400", recorder.Code)
	}
	if len(env.sitesStub.requests()) != 0 {
		t.Fatal("invalid adopt reached upstream")
	}

	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/adopt",
		`{"panel_id":7,"expected_root":"/www/wwwroot/portal","expected_domains":["portal.example.com"]}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("adopt status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/retire", `{"panel_id":7}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("retire status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	got := env.sitesStub.requests()
	if len(got) != 2 {
		t.Fatalf("upstream requests = %+v", got)
	}
	if got[0].DeployToken != "deploy-secret" || !strings.Contains(got[0].Body, `"expected_root":"/www/wwwroot/portal"`) {
		t.Fatalf("adopt forward = %+v", got[0])
	}
	if got[1].Path != "/api/v1/deploy/sites/portal/retire" || got[1].DeployToken != "deploy-secret" {
		t.Fatalf("retire forward = %+v", got[1])
	}
}

// --- 应用/回滚：202 执行记录包 data.execution，未批准 400 透传 ---

func TestSiteApplyRollbackExecution(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/apply", "", cookie)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("apply status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	execution, _ := data["execution"].(map[string]any)
	if execution == nil || execution["id"] != "exec-1" {
		t.Fatalf("apply data = %v", data)
	}
	if ledger := env.ledgerBytes(t); !strings.Contains(ledger, "site_apply") || !strings.Contains(ledger, "exec-1") {
		t.Fatalf("ledger missing apply execution metadata: %s", ledger)
	}

	// 未批准：上游 400 site_approval_required 原样透传。
	env.sitesStub.applyUnapproved = true
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/apply", "", cookie)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "site_approval_required") {
		t.Fatalf("unapproved apply status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	env.sitesStub.applyUnapproved = false

	// 回滚：可选 to 转发；空 body 也合法。
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/rollback", `{"to":"sha256:rel-old"}`, cookie)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("rollback status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/rollback", "", cookie)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("rollback without body status = %d", recorder.Code)
	}
	got := env.sitesStub.requests()
	var rollbackWithTo bool
	for _, req := range got {
		if strings.HasSuffix(req.Path, "/rollback") && strings.Contains(req.Body, `"to":"sha256:rel-old"`) {
			rollbackWithTo = true
		}
	}
	if !rollbackWithTo {
		t.Fatalf("rollback target not forwarded: %+v", got)
	}

	// 校验：200 逐项结果透传。
	recorder = doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/verify", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("verify status = %d", recorder.Code)
	}
	if data := decodeData(t, recorder); data["pass"] != true {
		t.Fatalf("verify data = %v", data)
	}
}

// --- 证书：流式保真 + 唯一标记串零泄漏 ---

func TestSiteCertificatePrivacy(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	marker := "KEYMARKER-8f2a9c1e-PRIVATE"
	body := `{"cert_pem":"-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n","key_pem":"-----BEGIN PRIVATE KEY-----\n` + marker + `\n-----END PRIVATE KEY-----\n","redirect_https":true}`
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/certificate", body, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("certificate status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	// 流式保真：上游收到的 body 与浏览器提交的逐字节一致。
	got := env.sitesStub.requests()
	if len(got) != 1 || got[0].Body != body {
		t.Fatalf("certificate body not forwarded verbatim: %+v", got)
	}
	if got[0].DeployToken != "deploy-secret" || got[0].OperatorToken != "" {
		t.Fatalf("certificate headers = %+v", got[0])
	}

	// 响应零泄漏：私钥标记与上游回显的 key_pem 都不得出现（脱敏层）。
	if strings.Contains(recorder.Body.String(), marker) || strings.Contains(recorder.Body.String(), "echoed-by-upstream") {
		t.Fatalf("certificate response leaked key material: %s", recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "deploy-secret") {
		t.Fatal("certificate response leaked deploy token")
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("certificate response Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}

	// 日志/台账/磁盘零泄漏。
	env.assertNoMarkerAnywhere(t, marker)
	if ledger := env.ledgerBytes(t); !strings.Contains(ledger, "site_certificate") {
		t.Fatalf("ledger missing certificate metadata: %s", ledger)
	}
}

// --- 证书：请求体超限拒绝 ---

func TestSiteCertificateOversize(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	marker := "KEYMARKER-OVERSIZE-PRIVATE"
	huge := `{"cert_pem":"x","key_pem":"` + marker + strings.Repeat("A", 64<<10) + `"}`

	// 已知长度超限：本地 400，不出站。
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/certificate", huge, cookie)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("oversize certificate status = %d, want 400", recorder.Code)
	}
	if len(env.sitesStub.requests()) != 0 {
		t.Fatal("oversize certificate reached upstream")
	}
	if strings.Contains(recorder.Body.String(), marker) {
		t.Fatal("oversize rejection echoed key material")
	}

	// 分块传输（长度未知）：流式读取时强制同一上限，失败按脱敏错误回。
	req := httptest.NewRequest(http.MethodPost, "/api/orchestration/sites/portal/certificate", strings.NewReader(huge))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("chunked oversize certificate accepted: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), marker) {
		t.Fatal("chunked oversize rejection echoed key material")
	}
	env.assertNoMarkerAnywhere(t, marker)
}

// --- 证书：错误脱敏（上游 message/params/data 可能含子进程输出） ---

func TestSiteCertificateErrorSanitized(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	marker := "KEYMARKER-STDERR-PRIVATE"
	env.sitesStub.certStatus = http.StatusBadRequest
	env.sitesStub.certErrorCode = "site_tls_invalid"
	env.sitesStub.certErrorMessage = "openssl failed: " + marker
	env.sitesStub.certErrorExtra = map[string]any{
		"params": map[string]any{"detail": marker},
		"data":   map[string]any{"stderr": marker},
	}

	body := `{"cert_pem":"c","key_pem":"` + marker + `"}`
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/certificate", body, cookie)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("certificate error status = %d, want 400", recorder.Code)
	}
	response := recorder.Body.String()
	if strings.Contains(response, marker) {
		t.Fatalf("certificate error leaked upstream detail: %s", response)
	}
	if !strings.Contains(response, "site_tls_invalid") {
		t.Fatalf("certificate error lost stable code: %s", response)
	}
	env.assertNoMarkerAnywhere(t, marker)
	// 台账保留稳定码供审计，但不携带敏感 message。
	if ledger := env.ledgerBytes(t); !strings.Contains(ledger, "site_tls_invalid") {
		t.Fatalf("ledger missing rejection code: %s", ledger)
	}
}

// --- 证书：重定向不重放（私钥绝不发往第二个目的地） ---

func TestSiteCertificateRedirectNeverReplayed(t *testing.T) {
	env := newSitesTestEnv(t, "deploy-secret", "operator-secret")
	cookie := login(t, &env.testEnv, "deploy-secret")

	var secondHits int
	var mu sync.Mutex
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		secondHits++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(second.Close)
	env.sitesStub.certRedirectTo = second.URL + "/steal"

	marker := "KEYMARKER-REDIRECT-PRIVATE"
	body := `{"cert_pem":"c","key_pem":"` + marker + `"}`
	recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/certificate", body, cookie)
	if recorder.Code == http.StatusOK || recorder.Code == http.StatusTemporaryRedirect {
		t.Fatalf("redirect followed or passed through: %d", recorder.Code)
	}
	mu.Lock()
	hits := secondHits
	mu.Unlock()
	if hits != 0 {
		t.Fatalf("private key replayed to redirect target (%d hits)", hits)
	}
	if strings.Contains(recorder.Body.String(), marker) {
		t.Fatal("redirect rejection echoed key material")
	}
	env.assertNoMarkerAnywhere(t, marker)
}

// --- 部署凭据缺失：站点变更 fail-closed ---

func TestSiteDeployTokenMissing(t *testing.T) {
	env := newSitesTestEnv(t, "", "operator-secret")
	for _, action := range []string{"apply", "certificate", "rollback", "verify"} {
		recorder := doJSON(t, &env.testEnv, http.MethodPost, "/api/orchestration/sites/portal/"+action, `{}`)
		if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "deploy_token_missing") {
			t.Fatalf("%s without deploy token: status=%d body=%s", action, recorder.Code, recorder.Body.String())
		}
	}
	if len(env.sitesStub.requests()) != 0 {
		t.Fatal("fail-closed actions reached upstream")
	}
}
