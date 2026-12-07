package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/models"
)

// 本文件锁定规格 knowledge/0009-armorial-first-run.md §Credentials and
// configuration 的密钥脱敏：发往浏览器的计划/运行/状态响应里，命中敏感词
// 的字段不得出现明文。

func TestRedactSecretsMasksNestedSecrets(t *testing.T) {
	raw := json.RawMessage(`{
		"project":"hrpauth",
		"mysql_password":"db-plaintext",
		"client_secret":"client-plaintext",
		"access_token":"token-plaintext",
		"api_key":"apikey-plaintext",
		"signing_key":"key-plaintext",
		"token_configured":true,
		"services":[
			{"name":"core","password":"nested-plaintext","port":2778},
			{"name":"webui","secret":"array-plaintext"}
		],
		"nested":{"deeper":{"api_key":"deep-plaintext","note":"keep-me"}}
	}`)

	redacted := redactSecrets(raw)
	body := string(redacted)

	for _, secret := range []string{
		"db-plaintext", "client-plaintext", "token-plaintext", "apikey-plaintext",
		"key-plaintext", "nested-plaintext", "array-plaintext", "deep-plaintext",
	} {
		if strings.Contains(body, secret) {
			t.Fatalf("redacted payload still contains %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, "opaque:") {
		t.Fatalf("redacted payload misses the opaque reference: %s", body)
	}

	// 非敏感字段原样保留。
	var decoded map[string]any
	if err := json.Unmarshal(redacted, &decoded); err != nil {
		t.Fatalf("redacted payload is not valid JSON: %v; body=%s", err, body)
	}
	if decoded["project"] != "hrpauth" {
		t.Fatalf("plain field lost: %+v", decoded)
	}
	if decoded["token_configured"] != true {
		t.Fatalf("boolean field lost: %+v", decoded)
	}
	services, _ := decoded["services"].([]any)
	if len(services) != 2 {
		t.Fatalf("array lost: %+v", decoded)
	}
	core, _ := services[0].(map[string]any)
	if core["name"] != "core" || core["port"] != float64(2778) {
		t.Fatalf("plain array item lost: %+v", core)
	}
	if core["password"] == "nested-plaintext" || !strings.HasPrefix(core["password"].(string), "opaque:") {
		t.Fatalf("array item secret not masked: %+v", core)
	}
	nested, _ := decoded["nested"].(map[string]any)
	deeper, _ := nested["deeper"].(map[string]any)
	if deeper["note"] != "keep-me" {
		t.Fatalf("plain nested field lost: %+v", deeper)
	}
	if !strings.HasPrefix(deeper["api_key"].(string), "opaque:") {
		t.Fatalf("deep secret not masked: %+v", deeper)
	}
}

func TestRedactSecretsKeepsExistingOpaqueReferences(t *testing.T) {
	raw := json.RawMessage(`{"secret_ref":"opaque:1a2b3c4d","password":"plaintext"}`)
	redacted := string(redactSecrets(raw))

	if !strings.Contains(redacted, `"secret_ref":"opaque:1a2b3c4d"`) {
		t.Fatalf("existing opaque reference must be preserved: %s", redacted)
	}
	if strings.Contains(redacted, "plaintext") {
		t.Fatalf("plaintext leaked: %s", redacted)
	}
}

func TestRedactSecretsKeepsPlainPayload(t *testing.T) {
	raw := json.RawMessage(`{"projects":[{"project":"core","healthy":true}],"count":1}`)
	redacted := redactSecrets(raw)
	var decoded map[string]any
	if err := json.Unmarshal(redacted, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	projects, _ := decoded["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("payload changed: %s", redacted)
	}
	first, _ := projects[0].(map[string]any)
	if first["project"] != "core" || first["healthy"] != true {
		t.Fatalf("payload changed: %s", redacted)
	}
	if decoded["count"] != float64(1) {
		t.Fatalf("number changed: %s", redacted)
	}
}

func TestRedactSecretsLeavesInvalidJSONUntouched(t *testing.T) {
	raw := json.RawMessage(`not json`)
	if string(redactSecrets(raw)) != string(raw) {
		t.Fatalf("invalid JSON must be returned unchanged: %s", redactSecrets(raw))
	}
}

func TestRedactDraftMasksSecretFields(t *testing.T) {
	cleaned := redactDraftMap(map[string]any{
		"project":        "hrpauth",
		"mysql_password": "db-plaintext",
		"nested":         map[string]any{"api_key": "apikey-plaintext"},
		"list":           []any{map[string]any{"secret": "list-plaintext"}},
	})

	encoded, _ := json.Marshal(cleaned)
	body := string(encoded)
	for _, secret := range []string{"db-plaintext", "apikey-plaintext", "list-plaintext"} {
		if strings.Contains(body, secret) {
			t.Fatalf("draft leaks %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, draftMaskValue) {
		t.Fatalf("draft misses the mask placeholder: %s", body)
	}
	if !strings.Contains(body, "hrpauth") {
		t.Fatalf("draft lost a plain field: %s", body)
	}
}

// newSecretStub 造一个会在负载里回显凭据的上游。
func newSecretStub(t *testing.T, token *string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/deploy/status", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"projects": []any{map[string]any{
					"project":      "hrpauth",
					"db_password":  "status-plaintext",
					"healthy":      true,
					"display_name": "HRPAuth",
				}},
			},
		})
	})
	mux.HandleFunc("GET /api/v1/deploy/manifests", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": models.DeployManifests{Count: 1, Projects: []models.DeployManifestEntry{
				{Project: "hrpauth", Manager: "tinyvisor", CanDeploy: true},
			}},
		})
	})
	mux.HandleFunc("POST /api/v1/deploy/run", func(w http.ResponseWriter, r *http.Request) {
		*token = r.Header.Get("X-Deploy-Token")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id":            "run-1",
				"type":          "deploy",
				"state":         "running",
				"deploy_secret": "run-plaintext",
			},
		})
	})
	upstream := httptest.NewServer(mux)
	t.Cleanup(upstream.Close)
	return upstream
}

func TestProxyResponsesAreRedacted(t *testing.T) {
	token := ""
	upstream := newSecretStub(t, &token)
	env := newRealEnvWithUpstream(t, upstream.URL, "deploy-secret")
	cookie := login(t, env, "deploy-secret")

	res := doJSON(t, env, http.MethodGet, "/api/orchestration/status", "", cookie)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if strings.Contains(res.Body.String(), "status-plaintext") {
		t.Fatalf("status response leaks a secret: %s", res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "opaque:") {
		t.Fatalf("status response misses the opaque reference: %s", res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "HRPAuth") {
		t.Fatalf("status response lost a plain field: %s", res.Body.String())
	}
}

func TestRedactionDoesNotTouchOutboundDeployToken(t *testing.T) {
	token := ""
	upstream := newSecretStub(t, &token)
	env := newRealEnvWithUpstream(t, upstream.URL, "deploy-secret")
	cookie := login(t, env, "deploy-secret")

	res := doJSON(t, env, http.MethodPost, "/api/orchestration/deploy", `{"projects":["hrpauth"]}`, cookie)
	if res.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if token != "deploy-secret" {
		t.Fatalf("outbound deploy token must still be injected, got %q", token)
	}
	if strings.Contains(res.Body.String(), "run-plaintext") {
		t.Fatalf("run response leaks a secret: %s", res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "opaque:") {
		t.Fatalf("run response misses the opaque reference: %s", res.Body.String())
	}
}
