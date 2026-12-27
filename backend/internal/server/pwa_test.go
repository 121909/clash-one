package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mihomo-verge/internal/mihomo"
	"mihomo-verge/internal/store"
)

func TestPanelInstallation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts()).Handler()
	get := func(path, mime string, code int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
		return w.Body.Bytes()
	}

	var manifest struct {
		StartURL string `json:"start_url"`
		Display  string
		Scope    string
		Icons    []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal(get("/manifest.webmanifest", "application/manifest+json", 200), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.StartURL != "./" || manifest.Scope != "./" || manifest.Display != "standalone" {
		t.Fatalf("unexpected launch settings: %+v", manifest)
	}
	available := map[int]bool{}
	for _, icon := range manifest.Icons {
		cfg, err := png.DecodeConfig(bytes.NewReader(get("/"+icon.Src, "image/png", 200)))
		if err != nil || icon.Sizes != fmt.Sprintf("%dx%d", cfg.Width, cfg.Height) {
			t.Fatalf("invalid installation icon %s: %v", icon.Src, err)
		}
		if icon.Purpose == "" || icon.Purpose == "any" {
			available[cfg.Width] = true
		}
	}
	if !available[192] || !available[512] {
		t.Fatal("missing standard installation icons")
	}
	get("/service-worker.js", "text/javascript", 200)
	get("/icons/missing.png", "", 404)
	get("/api/profiles", "application/json", http.StatusUnauthorized)
}
