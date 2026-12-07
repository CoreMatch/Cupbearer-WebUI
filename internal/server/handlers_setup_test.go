package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"HA-Services-MaintenanceView/internal/cupbearer"
	"HA-Services-MaintenanceView/internal/models"
	"HA-Services-MaintenanceView/internal/state"
)

func TestSuccessfulSetupRun(t *testing.T) {
	for _, tc := range []struct {
		name, kind, state, outcome string
		want                       bool
	}{
		{"deploy", "deploy", "done", "deployed", true},
		{"up to date", "deploy", "done", "up-to-date", true},
		{"container", "container-trigger", "done", "triggered", true},
		{"dry run", "deploy", "done", "dry-run", false},
		{"failed", "deploy", "failed", "deployed", false},
		{"running", "deploy", "running", "deployed", false},
		{"only external", "deploy", "done", "reachable", false},
		{"rollback", "rollback", "done", "deployed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := models.RunSummary{Type: tc.kind, State: tc.state, Outcomes: map[string]int{tc.outcome: 1}}
			if got := successfulSetupRun(run); got != tc.want {
				t.Fatalf("successfulSetupRun = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSetupRecoversFromExistingDeploy(t *testing.T) {
	env := newTestEnv(t, "")
	for _, offline := range []bool{false, true} {
		if offline {
			env.stub.server.Close()
		}
		res := doJSON(t, env, http.MethodGet, "/api/setup", "")
		if res.Code != http.StatusOK || decodeData(t, res)["complete"] != true {
			t.Fatalf("offline=%v: status=%d body=%s", offline, res.Code, res.Body.String())
		}
	}
}

func TestSetupPersistsSuccessfulImport(t *testing.T) {
	env := newTestEnv(t, "test-token")
	session := login(t, env, "test-token")
	imported := doJSON(t, env, http.MethodPost, "/api/orchestration/discovery/import", `{"root":"/srv/apps","import_manifests":true}`, session)
	if imported.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", imported.Code, imported.Body.String())
	}
	env.stub.server.Close()
	res := doJSON(t, env, http.MethodGet, "/api/setup", "", session)
	if res.Code != http.StatusOK || decodeData(t, res)["complete"] != true {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestSetupDistinguishesImportedManifestsFromScannedProjects(t *testing.T) {
	for _, imported := range []bool{false, true} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/deploy/runs", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": models.RunsList{Runs: []models.RunSummary{
					{Type: "deploy", State: "done", Outcomes: map[string]int{"dry-run": 1}},
				}},
			})
		})
		mux.HandleFunc("GET /api/v1/deploy/manifests", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": models.DeployManifests{Count: 1, Projects: []models.DeployManifestEntry{
					{Project: "legacy", Manager: "manual", Imported: imported},
				}},
			})
		})
		upstream := httptest.NewServer(mux)
		t.Cleanup(upstream.Close)

		cfg := models.DefaultConfig()
		cfg.State.ProjectsPath = t.TempDir() + "/projects.json"
		env := &testEnv{router: NewRouter(cfg, cupbearer.NewClient(upstream.URL), state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), NewRequestLog())}
		res := doJSON(t, env, http.MethodGet, "/api/setup", "")
		if res.Code != http.StatusOK || decodeData(t, res)["complete"] != imported {
			t.Fatalf("imported=%v: status=%d body=%s", imported, res.Code, res.Body.String())
		}
	}
}
