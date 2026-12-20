package server

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"Cupbearer-WebUI/frontend"
)

func TestEmbeddedBrandOverridesOldFrontend(t *testing.T) {
	env := newSecurityEnv(t, nil, false)
	for path, data := range map[string][]byte{
		"/favicon.ico": frontend.Favicon,
		"/brand/ha-cupbearer-symbol-reverse-white.svg": frontend.Symbol,
		"/brand/armorial-symbol-reverse-white.svg":     frontend.Symbol,
	} {
		old := filepath.Join(env.cfg.Server.FrontendDist, path)
		if err := os.MkdirAll(filepath.Dir(old), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("old"), 0644); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		env.router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || len(data) == 0 || !bytes.Equal(w.Body.Bytes(), data) {
			t.Errorf("missing embedded brand at %s (status %d)", path, w.Code)
		}
	}
}
