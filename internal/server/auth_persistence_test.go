package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"HA-Services-MaintenanceView/internal/cupbearer"
	"HA-Services-MaintenanceView/internal/models"
	"HA-Services-MaintenanceView/internal/state"
)

// 会话持久化回归锁：服务端会话永不过期，落盘后重启不丢；
// 登出同样落盘；损坏文件降级为空表而不是拒绝启动。

// newPersistenceEnv 组装一个会话落盘到指定路径的 MV 路由（开启鉴权，
// 不开回环免登录），模拟一次进程启动。
func newPersistenceEnv(t *testing.T, sessionsPath string) *testEnv {
	t.Helper()
	stub := newStubCupbearer(t)

	cfg := models.DefaultConfig()
	cfg.Cupbearer.BaseURL = stub.server.URL
	cfg.Cupbearer.Token = "deploy-secret"
	cfg.Server.FrontendDist = t.TempDir()
	cfg.State.ProjectsPath = t.TempDir() + "/projects.json"
	cfg.State.SessionsPath = sessionsPath

	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)

	store := state.NewStore(cfg.State.ProjectsPath)
	sessions := NewSessionStore(sessionsPath)
	router := NewRouter(cfg, client, store, sessions, requestLog)

	return &testEnv{router: router, stub: stub, cfg: cfg}
}

func findSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == sessionCookieName {
			return ck
		}
	}
	t.Fatal("session cookie not set")
	return nil
}

// 会话落盘后重建 store（等价于进程重启）仍然有效；文件权限 0600。
func TestSessionsSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "sessions.json")

	s1 := NewSessionStore(path)
	id, err := s1.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("sessions file not written: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("sessions file perm=%o want 600 (session IDs are credentials)", perm)
	}

	s2 := NewSessionStore(path) // "重启"
	if !s2.Valid(id) {
		t.Fatal("session must survive restart (persisted store)")
	}
	if s2.Valid("not-a-session") {
		t.Fatal("unknown session id must be rejected")
	}
}

// 登出落盘：重启后被注销的会话不得复活。
func TestRevokePersistedAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")

	s1 := NewSessionStore(path)
	id, err := s1.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	s1.Revoke(id)
	if s1.Valid(id) {
		t.Fatal("revoked session must be invalid immediately")
	}

	s2 := NewSessionStore(path)
	if s2.Valid(id) {
		t.Fatal("revoked session must NOT come back after restart")
	}
}

// 损坏文件：显式降级为空表（重新登录），且后续写入能修复文件。
func TestCorruptSessionFileDegradesToEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewSessionStore(path)
	if s.Valid("anything") {
		t.Fatal("corrupt file must degrade to empty session set")
	}
	id, err := s.Create()
	if err != nil {
		t.Fatalf("create after corrupt-file degrade: %v", err)
	}
	if !NewSessionStore(path).Valid(id) {
		t.Fatal("create must overwrite corrupt file with a valid one")
	}
}

// 落盘失败：Create 报错并回滚内存（不签发重启即丢的会话）。
func TestCreateFailsWhenPersistFails(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 父目录位置被普通文件占住 → MkdirAll 必然失败。
	s := NewSessionStore(filepath.Join(blocker, "sessions.json"))
	id, err := s.Create()
	if err == nil {
		t.Fatal("Create must fail when persistence fails")
	}
	if id != "" || s.Valid(id) {
		t.Fatal("failed Create must not leave a session behind")
	}
}

// Cookie Max-Age 取浏览器上限（400 天）；服务端无过期由上面的成员校验保证。
func TestSessionCookieMaxAge(t *testing.T) {
	env := newPersistenceEnv(t, filepath.Join(t.TempDir(), "sessions.json"))
	rec := doJSON(t, env, http.MethodPost, "/api/session/login", `{"token":"deploy-secret"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	ck := findSessionCookie(t, rec)
	if want := int(cookieMaxAge.Seconds()); ck.MaxAge != want {
		t.Fatalf("cookie Max-Age=%d want %d (browser cap, server-side never expires)", ck.MaxAge, want)
	}
}

// 端到端：登录 → 重建路由（重启）→ 旧 Cookie 仍可用；登出 → 再重启 → 401。
func TestHTTPSessionSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")

	env1 := newPersistenceEnv(t, path)
	rec := doJSON(t, env1, http.MethodPost, "/api/session/login", `{"token":"deploy-secret"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	ck := findSessionCookie(t, rec)

	env2 := newPersistenceEnv(t, path) // "重启"
	rec = doJSON(t, env2, http.MethodGet, "/api/orchestration/status", "", ck)
	if rec.Code != http.StatusOK {
		t.Fatalf("session must survive restart: status=%d want 200; body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, env2, http.MethodPost, "/api/session/logout", "", ck)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout failed: %d %s", rec.Code, rec.Body.String())
	}

	env3 := newPersistenceEnv(t, path) // 再"重启"
	rec = doJSON(t, env3, http.MethodGet, "/api/orchestration/status", "", ck)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out session must stay dead after restart: status=%d want 401", rec.Code)
	}
}