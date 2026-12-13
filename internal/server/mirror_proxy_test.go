package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// mirrorStub 是一个最小上游：同时承担主编排监听面（/api/v1/*，X-Deploy-Token）
// 与分发管理面（/v1/admin/*，Bearer），并记录面板最后一次上送的请求体与身份头。
type mirrorStub struct {
	server *httptest.Server

	// policyMissing 模拟原站形态：镜像策略面返回 404。
	policyMissing bool
	// policyManagedBy / policyConfigSource 模拟外管节点（只读）。
	policyManagedBy    string
	policyConfigSource string

	lastSyncBody       string
	lastApplyBody      string
	lastPreview        string
	adminAuthHead      string
	orchestrationToken string
	calls              []string
}

func newMirrorStub(t *testing.T) *mirrorStub {
	t.Helper()
	stub := &mirrorStub{}
	ok := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "ok", "data": data})
	}
	// 同步完成时间取当前时刻的相对值，保证新鲜度判定不随运行日期漂移。
	stamp := func(offset time.Duration) string {
		return time.Now().UTC().Add(offset).Format(time.RFC3339)
	}

	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.calls = append(stub.calls, r.Method+" "+r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/v1/deploy/status":
			stub.orchestrationToken = r.Header.Get("X-Deploy-Token")
			ok(w, gin.H{"distribution": gin.H{"enabled": true, "listen": "127.0.0.1:2780"}})
		case r.URL.Path == "/api/v1/distribution/mirror/policy" && r.Method == http.MethodGet:
			if stub.policyMissing {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": "mirror_not_configured"})
				return
			}
			managedBy := stub.policyManagedBy
			if managedBy == "" {
				managedBy = "internal"
			}
			policy := gin.H{
				"managed_by": managedBy,
				"role":       "mirror",
				"digest":     "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				"sync":       gin.H{"enabled": true, "interval_seconds": 60},
				"storage":    gin.H{"retain_unlisted": true, "disk_budget_bytes": 5368709120, "used_bytes": 1024},
				"website":    gin.H{"enabled": true, "exposure": "full", "base_path": "/_mirror"},
				"registration": gin.H{"accepts_downstreams": true,
					"distribution_base_url": stub.server.URL},
				"upstream": gin.H{"base_url": "http://origin.internal:2780", "credential_present": true},
				"last_run": gin.H{"run_id": "run-1", "state": "succeeded", "completed_at": stamp(-30 * time.Second)},
			}
			if stub.policyConfigSource != "" {
				policy["config_source"] = stub.policyConfigSource
			}
			ok(w, policy)
		case r.URL.Path == "/api/v1/distribution/sync/runs" && r.Method == http.MethodGet:
			ok(w, gin.H{"runs": []gin.H{{
				"run_id": "run-1", "state": "succeeded", "trigger": "manual",
				"started_at": stamp(-90 * time.Second), "completed_at": stamp(-30 * time.Second),
				"outcome_class": "space_low", "detail_code": "mirror_space_low",
				"detail_params": gin.H{"budget_bytes": 1}, "detail": "水位不足",
			}}, "next_cursor": "", "total": 1, "active_run_id": ""})
		case r.URL.Path == "/api/v1/distribution/sync/runs" && r.Method == http.MethodPost:
			stub.lastSyncBody = string(body)
			ok(w, gin.H{"run": gin.H{"run_id": "run-2", "state": "queued"}, "already_active": true})
		case r.URL.Path == "/api/v1/distribution/mirror/policy/preview" && r.Method == http.MethodPost:
			stub.lastPreview = string(body)
			ok(w, gin.H{"digest": "sha256:bbbb", "changed_fields": []string{"subscriptions"},
				"can_apply": true, "requires": gin.H{"resync": true}})
		case r.URL.Path == "/api/v1/distribution/mirror/policy/apply" && r.Method == http.MethodPost:
			stub.lastApplyBody = string(body)
			ok(w, gin.H{"policy": gin.H{"digest": "sha256:bbbb"}, "applied_at": stamp(0),
				"config_path": "/etc/cupbearer/mirror.yaml",
				"run":         gin.H{"run_id": "run-3", "state": "queued"}})
		case r.URL.Path == "/api/v1/distribution/nodes/edge-a" && r.Method == http.MethodGet:
			ok(w, gin.H{"node_id": "edge-a", "revoked": false, "channels": []string{"release"},
				"last_pull_at": stamp(-2 * time.Minute), "last_pull_outcome": "ok"})
		case r.URL.Path == "/v1/admin/nodes" && r.Method == http.MethodGet:
			stub.adminAuthHead = r.Header.Get("Authorization")
			ok(w, gin.H{"nodes": []gin.H{{
				"node_id": "edge-a", "public_key": "cHVibGljS2V5", "channels": []string{"release"},
				"created": stamp(-24 * time.Hour), "revoked": false,
				"last_pull_at": stamp(-2 * time.Minute), "last_pull_outcome": "ok",
			}}})
		case r.URL.Path == "/v1/admin/nodes" && r.Method == http.MethodPost:
			stub.adminAuthHead = r.Header.Get("Authorization")
			ok(w, gin.H{"node_id": "edge-b", "public_key": "cHVibGljS2V5",
				"private_key": "cHJpdmF0ZUtleQ==", "channels": []string{"release"}})
		case r.URL.Path == "/v1/admin/nodes/edge-a" && r.Method == http.MethodDelete:
			ok(w, gin.H{"node_id": "edge-a", "revoked": true})
		case r.URL.Path == "/api/v1/deploy/deliveries/d-1/apply" && r.Method == http.MethodPost:
			ok(w, gin.H{"id": "exec-1", "state": "running", "started_at": stamp(0)})
		case r.URL.Path == "/api/v1/deploy/snapshots" && r.Method == http.MethodGet:
			ok(w, gin.H{"snapshots": []gin.H{{
				"snapshot_id": "snap-1", "project": "mca-server", "availability": "available",
				"download_available": true, "delete_available": true,
			}}, "next_cursor": ""})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": "not_found"})
		}
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

// newMirrorEnv 返回面板路由与上游替身：断言上送形状要用后者。
func newMirrorEnv(t *testing.T) (*testEnv, *mirrorStub) {
	t.Helper()
	stub := newMirrorStub(t)
	cfg := models.DefaultConfig()
	cfg.Cupbearer.BaseURL = stub.server.URL
	cfg.Cupbearer.Token = "deploy-secret"
	cfg.Cupbearer.DistributionURL = stub.server.URL
	cfg.Cupbearer.DistributionAdminToken = "origin-admin-token"
	cfg.Server.FrontendDist = t.TempDir()
	cfg.State.ProjectsPath = t.TempDir() + "/projects.json"
	cfg.State.MirrorOpsPath = t.TempDir() + "/mirror-ops.json"

	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	client.SetDistributionAdmin(cfg.Cupbearer.DistributionURL, cfg.Cupbearer.DistributionAdminToken)

	router := NewRouter(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
	return &testEnv{router: router, cfg: cfg}, stub
}

// TestMirrorOverviewIsFlatContractView 锁住契约 MirrorOverview 的扁平形状：
// 不出现面板自造的 origin/syncs 包装，也不泄露宿主路径。
func TestMirrorOverviewIsFlatContractView(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/overview", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["node_role"] != "mirror" {
		t.Fatalf("node_role = %v, want mirror", data["node_role"])
	}
	for _, legacy := range []string{"origin", "syncs", "nodes"} {
		if _, ok := data[legacy]; ok {
			t.Fatalf("overview kept legacy wrapper key %q: %v", legacy, data[legacy])
		}
	}
	storage, _ := data["storage"].(map[string]any)
	if storage["budget_bytes"] == nil || storage["used_bytes"] == nil {
		t.Fatalf("storage not mapped from upstream disk_budget_bytes: %v", storage)
	}
	if storage["low_space"] != true {
		t.Fatalf("low_space should be derived from outcome_class=space_low: %v", storage)
	}
	exposure, _ := data["exposure"].(map[string]any)
	if exposure["website_enabled"] != true || exposure["mode"] != "full" {
		t.Fatalf("exposure keys wrong: %v", exposure)
	}
	if _, ok := exposure["anonymous_reads_enabled"]; ok {
		t.Fatal("anonymous_reads_enabled must be omitted when unobservable")
	}
	freshness, _ := data["freshness"].(map[string]any)
	if freshness["state"] != "current" || freshness["last_success_at"] == nil {
		t.Fatalf("freshness wrong: %v", freshness)
	}
	lastRun, ok := data["last_run"].(map[string]any)
	if !ok || lastRun["run_id"] != "run-1" {
		t.Fatalf("last_run must carry the full sync run object: %v", data["last_run"])
	}
	if _, ok := lastRun["detail_params"].(map[string]any); !ok {
		t.Fatalf("last_run lost detail_params: %v", lastRun)
	}
	capabilities, _ := data["capabilities"].(map[string]any)
	if capabilities["sync_trigger"] != true || capabilities["policy_edit"] != true ||
		capabilities["node_registry"] != true || capabilities["origin_release_maintenance"] != false {
		t.Fatalf("capabilities wrong: %v", capabilities)
	}
	if capabilities["origin_credential_held"] != true {
		t.Fatalf("origin_credential_held wrong: %v", capabilities)
	}
	issues, _ := data["issues"].([]any)
	if len(issues) == 0 {
		t.Fatal("space_low run must surface an issue")
	}
	if strings.Contains(recorder.Body.String(), "/etc/cupbearer") ||
		strings.Contains(recorder.Body.String(), "origin-admin-token") {
		t.Fatal("host path or credential leaked into the overview")
	}
}

// TestMirrorOverviewReportsOriginRole 覆盖原站形态：策略面 404 是预期状态，
// 节点角色按 origin 报告而不是整页失败，发布维护能力随之打开。
func TestMirrorOverviewReportsOriginRole(t *testing.T) {
	env, stub := newMirrorEnv(t)
	stub.policyMissing = true
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/overview", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["node_role"] != "origin" {
		t.Fatalf("node_role = %v, want origin", data["node_role"])
	}
	capabilities, _ := data["capabilities"].(map[string]any)
	if capabilities["origin_release_maintenance"] != true || capabilities["sync_trigger"] != false ||
		capabilities["policy_edit"] != false {
		t.Fatalf("origin capabilities wrong: %v", capabilities)
	}
	// 策略缺失时观测不到 registration，不得据此误报「未开放下游登记」。
	for _, issue := range data["issues"].([]any) {
		entry, _ := issue.(map[string]any)
		if entry["code"] == "mirror_registration_unsupported" {
			t.Fatalf("registration issue invented from an absent policy: %v", data["issues"])
		}
	}
}

// TestMirrorOverviewMarksExternalManagement 锁住外管节点的只读表达：
// 契约没有 managed_externally 拒绝码，只读靠 managed_by + config_source。
func TestMirrorOverviewMarksExternalManagement(t *testing.T) {
	env, stub := newMirrorEnv(t)
	stub.policyManagedBy = "external"
	stub.policyConfigSource = "systemd unit cupbearer-mirror.service"
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/overview", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["managed_by"] != "external" || data["config_source"] != "systemd unit cupbearer-mirror.service" {
		t.Fatalf("external management not published: %v", data)
	}
	capabilities, _ := data["capabilities"].(map[string]any)
	if capabilities["policy_edit"] != false {
		t.Fatalf("externally managed policy must be read-only: %v", capabilities)
	}
	if capabilities["sync_trigger"] != true {
		t.Fatalf("sync triggering stays available under external management: %v", capabilities)
	}
	found := false
	for _, issue := range data["issues"].([]any) {
		entry, _ := issue.(map[string]any)
		if entry["code"] == "mirror_managed_externally" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no read-only explanation issued: %v", data["issues"])
	}
}

func TestMirrorSyncTriggerForwardsTopLevelScope(t *testing.T) {
	env, stub := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodPost, "/api/mirror/sync/runs",
		`{"projects":["mca-server"],"channels":["release"],"retry_failed":true,"reason":"目录过期"}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(stub.lastSyncBody, `"scope"`) {
		t.Fatalf("upstream got a scope wrapper it never accepts: %s", stub.lastSyncBody)
	}
	if !strings.Contains(stub.lastSyncBody, `"projects":["mca-server"]`) ||
		!strings.Contains(stub.lastSyncBody, `"retry_failed":true`) {
		t.Fatalf("upstream body wrong: %s", stub.lastSyncBody)
	}
	if strings.Contains(stub.lastSyncBody, "目录过期") {
		t.Fatal("reason must stay in the panel ledger, not upstream")
	}
	data := decodeData(t, recorder)
	if data["already_active"] != true {
		t.Fatalf("already_active lost: %v", data)
	}
}

func TestMirrorPolicyApplyStripsHostPathsAndRenamesRun(t *testing.T) {
	env, stub := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodPost, "/api/mirror/policy/apply",
		`{"patch":{"sync":{"enabled":true,"interval_seconds":300}},"preview_digest":"sha256:bbbb","reason":"降低上游压力"}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if strings.Contains(body, "config_path") || strings.Contains(body, "/etc/cupbearer") {
		t.Fatalf("host config path leaked: %s", body)
	}
	if !strings.Contains(stub.lastApplyBody, `"preview_digest":"sha256:bbbb"`) {
		t.Fatalf("preview digest must reach the upstream apply: %s", stub.lastApplyBody)
	}
	if !strings.Contains(stub.lastApplyBody, `"sync"`) || strings.Contains(stub.lastApplyBody, `"schedule"`) {
		t.Fatalf("patch keys wrong: %s", stub.lastApplyBody)
	}
	data := decodeData(t, recorder)
	run, _ := data["sync_run"].(map[string]any)
	if run == nil || run["run_id"] != "run-3" {
		t.Fatalf("upstream run must be published as sync_run: %v", data)
	}
	if _, ok := data["run"]; ok {
		t.Fatalf("legacy run key still present: %v", data)
	}
}

func TestMirrorPolicyPreviewRejectsEmptyPatch(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodPost, "/api/mirror/policy/preview", `{}`, cookie)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "mirror_policy_invalid") {
		t.Fatalf("body = %s", recorder.Body.String())
	}
}

func TestMirrorPolicyPreviewForwardsContractPatchKeys(t *testing.T) {
	env, stub := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodPost, "/api/mirror/policy/preview",
		`{"subscriptions":[{"project":"mca-server","channels":[{"channel":"release","selector":"latest"}]}],
		  "website":{"enabled":true,"exposure":"limited"},"storage":{"disk_budget_bytes":1024},
		  "notes":"部署者字段不该上送","managed_by":"external"}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(stub.lastPreview, `"subscriptions"`) || !strings.Contains(stub.lastPreview, `"website"`) {
		t.Fatalf("preview patch lost keys: %s", stub.lastPreview)
	}
	// 部署者归属与备注属配置文件，不进面板可改子集（透传只会换来一个 400）。
	if strings.Contains(stub.lastPreview, "managed_by") || strings.Contains(stub.lastPreview, "notes") {
		t.Fatalf("preview forwarded fields the operator cannot own: %s", stub.lastPreview)
	}
	data := decodeData(t, recorder)
	if data["digest"] != "sha256:bbbb" {
		t.Fatalf("preview summary field is `digest`: %v", data)
	}
}

func TestMirrorSyncRunsValidatesLimitRange(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	for _, query := range []string{"limit=0", "limit=501", "limit=abc"} {
		recorder := doJSON(t, env, http.MethodGet, "/api/mirror/sync/runs?"+query, "", cookie)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400; body=%s", query, recorder.Code, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), "invalid_request") {
			t.Fatalf("%s body = %s", query, recorder.Body.String())
		}
	}
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/sync/runs?limit=200&state=succeeded", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "run-1") {
		t.Fatalf("run page lost: %s", recorder.Body.String())
	}
}

// TestMirrorNodesHidePrivateMaterial 校验列表只投影契约字段（公钥只给指纹），
// 注册回执按契约返回 handoff 且私钥只出现在该次响应里。
func TestMirrorNodesHidePrivateMaterial(t *testing.T) {
	env, stub := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/nodes", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.adminAuthHead != "Bearer origin-admin-token" {
		t.Fatalf("registry call must carry the server-held credential, got %q", stub.adminAuthHead)
	}
	body := recorder.Body.String()
	if strings.Contains(body, "cHVibGljS2V5") || strings.Contains(body, `public_key"`) {
		t.Fatalf("raw public key published in the list: %s", body)
	}
	data := decodeData(t, recorder)
	nodes, _ := data["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("nodes = %v", data["nodes"])
	}
	node, _ := nodes[0].(map[string]any)
	if node["node_id"] != "edge-a" || node["public_key_fingerprint"] == nil || node["last_pull_at"] == nil {
		t.Fatalf("node summary wrong: %v", node)
	}
	if _, ok := node["status"]; ok {
		t.Fatalf("panel invented a status field the contract does not define: %v", node)
	}

	recorder = doJSON(t, env, http.MethodPost, "/api/mirror/nodes", `{"node_id":"edge-b","channels":["release"]}`, cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("register status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("handoff response must be no-store, got %q", got)
	}
	handoff := decodeData(t, recorder)
	if handoff["node_id"] != "edge-b" || handoff["node_private_key"] != "cHJpdmF0ZUtleQ==" || handoff["shown_once"] != true {
		t.Fatalf("handoff wrong: %v", handoff)
	}
	guide, _ := handoff["setup_guide_url"].(string)
	if !strings.HasSuffix(guide, "/_mirror/setup/downstream") {
		t.Fatalf("setup guide url must point at the real catalogue page, got %q", guide)
	}
	if _, ok := handoff["handoff"]; ok {
		t.Fatal("handoff must not be nested again")
	}

	// 非法节点名在面板边界就被挡下，不进路径段。
	recorder = doJSON(t, env, http.MethodPost, "/api/mirror/nodes", `{"node_id":"../etc"}`, cookie)
	if recorder.Code != http.StatusBadRequest ||
		!strings.Contains(recorder.Body.String(), "mirror_downstream_name_invalid") {
		t.Fatalf("invalid node_id status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	recorder = doJSON(t, env, http.MethodGet, "/api/mirror/nodes/edge%20a", "", cookie)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_mirror_request") {
		t.Fatalf("path-unsafe node id status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	recorder = doJSON(t, env, http.MethodPost, "/api/mirror/policy/preview", `not-json`, cookie)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_mirror_request") {
		t.Fatalf("malformed json status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
}

// TestMirrorNodeDetailIsPassthrough 锁住详情面：契约 data 直接引用上游
// DistributionNodeDetail，面板不裁剪、不重命名。
func TestMirrorNodeDetailIsPassthrough(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/mirror/nodes/edge-a", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["node_id"] != "edge-a" || data["last_pull_outcome"] != "ok" {
		t.Fatalf("detail lost upstream fields: %v", data)
	}
}

func TestMirrorNodeRevokePublishesEffect(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodDelete, "/api/mirror/nodes/edge-a", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if data["node_id"] != "edge-a" || data["revoked"] != true {
		t.Fatalf("revoke receipt wrong: %v", data)
	}
	for _, key := range []string{"effect", "effect_code", "affected_nodes"} {
		if data[key] == nil {
			t.Fatalf("revoke receipt missing contract key %q: %v", key, data)
		}
	}
}

func TestMirrorAndDeliveryRoutesFailClosedWithoutSession(t *testing.T) {
	env, _ := newMirrorEnv(t)
	for _, path := range []string{"/api/mirror/overview", "/api/mirror/nodes", "/api/orchestration/deliveries",
		"/api/orchestration/snapshots?project=demo", "/api/distribution/credential"} {
		recorder := doJSON(t, env, http.MethodGet, path, "")
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s status = %d, want 401; body=%s", path, recorder.Code, recorder.Body.String())
		}
	}
}

func TestDeliveryApplyPublishesExecutionRecord(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodPost, "/api/orchestration/deliveries/d-1/apply", `{}`, cookie)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	execution, _ := data["execution"].(map[string]any)
	if execution == nil || execution["id"] != "exec-1" {
		t.Fatalf("contract requires data.execution: %v", data)
	}
}

func TestSnapshotsListForwardsPage(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/orchestration/snapshots?project=mca-server", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	data := decodeData(t, recorder)
	if _, ok := data["snapshots"].([]any); !ok {
		t.Fatalf("contract page key is snapshots: %v", data)
	}
	if _, ok := data["items"]; ok {
		t.Fatalf("legacy items key revived: %v", data)
	}
}

func TestDistributionCredentialNeverEchoesToken(t *testing.T) {
	env, _ := newMirrorEnv(t)
	cookie := login(t, env, "deploy-secret")
	recorder := doJSON(t, env, http.MethodGet, "/api/distribution/credential", "", cookie)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if strings.Contains(body, "origin-admin-token") {
		t.Fatal("credential value echoed to the browser")
	}
	data := decodeData(t, recorder)
	if data["configured"] != true || data["source"] != "server_config" || data["fingerprint"] == "" {
		t.Fatalf("credential status wrong: %v", data)
	}
}

func stringOr(value any) string {
	text, _ := value.(string)
	return text
}
