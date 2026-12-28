package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"mihomo-verge/internal/mihomo"
	"mihomo-verge/internal/store"
	"mihomo-verge/internal/warp"
)

func TestWarpEnableStandbyAndDisable(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts())
	s.registerWarp = func(context.Context, string) (warp.Identity, error) {
		return warp.Identity{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.10", IPv6: "2001:db8::10"}, nil
	}
	var candidates []string
	s.applyConfig = func(_ context.Context, data []byte, _ bool, commit func() error) error {
		candidates = append(candidates, string(data))
		return commit()
	}
	s.probeWarp = func(_ context.Context, d *warp.Device) (int64, error) {
		if d.Network == "h3" {
			return 23, nil
		}
		return 24, nil
	}
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	w := call(http.MethodPost, "/api/system/warp/enable")
	if w.Code != http.StatusOK || len(candidates) != 1 || !strings.Contains(candidates[0], "type: masque") {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private-key") || strings.Contains(w.Body.String(), "test-private-key") {
		t.Fatal("enable response leaked credentials")
	}
	profile := store.Profile{ID: "profile-1", Name: "test", Type: "local", UseTemplate: false, RawContent: "proxies:\n  - {name: node, type: socks5, server: 192.0.2.1, port: 1080}\nrules: [MATCH,DIRECT]\n"}
	if err := st.UpsertProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := st.SetActiveProfile(profile.ID); err != nil {
		t.Fatal(err)
	}
	w = call(http.MethodGet, "/api/profiles/profile-1/yaml")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "test-private-key") || !strings.Contains(w.Body.String(), "private-key: '***'") {
		t.Fatalf("redacted profile yaml failed: %d %s", w.Code, w.Body.String())
	}
	info, err := os.Stat(filepath.Join(dir, "warp", "devices.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("device file mode: %v", err)
	}
	w = call(http.MethodPost, "/api/system/warp/disable")
	if w.Code != http.StatusOK || len(candidates) != 2 || strings.Contains(candidates[1], "type: masque") {
		t.Fatalf("disable failed: %d %s", w.Code, w.Body.String())
	}
}

func TestWarpEnableMinimalTemplate(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := store.Profile{ID: "minimal", Name: "test", Type: "local", UseTemplate: true, Template: store.TemplateMinimal, RawContent: "socks5://192.0.2.1:1080#node"}
	if err := st.UpsertProfile(p); err != nil {
		t.Fatal(err)
	}
	if err := st.SetActiveProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts())
	s.registerWarp = func(context.Context, string) (warp.Identity, error) {
		return warp.Identity{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.10", IPv6: "2001:db8::10"}, nil
	}
	s.probeWarp = func(context.Context, *warp.Device) (int64, error) { return 23, nil }
	var candidate []byte
	s.applyConfig = func(_ context.Context, data []byte, _ bool, commit func() error) error {
		candidate = data
		return commit()
	}
	r := httptest.NewRequest(http.MethodPost, "/api/system/warp/enable", nil)
	r.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	var doc struct {
		Groups []struct {
			Name, Type string
			Proxies    []string
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(candidate, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Groups) != 2 {
		t.Fatalf("unexpected candidate groups: %+v", doc.Groups)
	}
	if inner := doc.Groups[0]; inner.Name != "🚀 节点选择" || inner.Type != "fallback" || !slices.Equal(inner.Proxies, []string{"node"}) {
		t.Fatalf("unexpected candidate inner group: %+v", inner)
	}
	if outer := doc.Groups[1]; outer.Name != "⚡ 故障转移" || outer.Type != "fallback" || !slices.Equal(outer.Proxies, []string{"🚀 节点选择", "🛡️ WARP"}) {
		t.Fatalf("unexpected candidate outer fallback group: %+v", outer)
	}
	rulesReq := httptest.NewRequest(http.MethodGet, "/api/profiles/minimal/yaml?rules=1", nil)
	rulesReq.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
	rulesResp := httptest.NewRecorder()
	s.Handler().ServeHTTP(rulesResp, rulesReq)
	if rulesResp.Code != http.StatusOK {
		t.Fatalf("rules preview failed: %d %s", rulesResp.Code, rulesResp.Body.String())
	}
	var rulesView struct {
		Groups []string `json:"groups"`
		Rules  []string `json:"rules"`
	}
	if err := json.Unmarshal(rulesResp.Body.Bytes(), &rulesView); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rulesView.Groups, "⚡ 故障转移") || !slices.Contains(rulesView.Rules, "MATCH,⚡ 故障转移") {
		t.Fatalf("rules preview omitted outer fallback: %+v", rulesView)
	}
}

func TestWarpH3FallsBackToH2(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts())
	s.registerWarp = func(context.Context, string) (warp.Identity, error) {
		return warp.Identity{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.10", IPv6: "2001:db8::10"}, nil
	}
	s.applyConfig = func(_ context.Context, _ []byte, _ bool, commit func() error) error { return commit() }
	var networks []string
	s.probeWarp = func(_ context.Context, d *warp.Device) (int64, error) {
		networks = append(networks, d.Network)
		if d.Network == "h3" {
			return 0, context.Canceled
		}
		return 19, nil
	}
	r := httptest.NewRequest(http.MethodPost, "/api/system/warp/enable", nil)
	r.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK || strings.Join(networks, ",") != "h3,h2" {
		t.Fatalf("fallback failed: %d %s %v", w.Code, w.Body.String(), networks)
	}
	var got struct {
		Status warp.Status `json:"status"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.Status.Device == nil || got.Status.Device.Network != "h2" {
		t.Fatal("H2 was not persisted")
	}
}

func TestWarpReEnrollFailureKeepsOldDevice(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts())
	identityA := warp.Identity{PrivateKey: "test-private-key-a", PublicKey: "test-public-key-a", IP: "192.0.2.10", IPv6: "2001:db8::10"}
	identityB := warp.Identity{PrivateKey: "test-private-key-b", PublicKey: "test-public-key-b", IP: "192.0.2.11", IPv6: "2001:db8::11"}
	s.registerWarp = func(context.Context, string) (warp.Identity, error) { return identityA, nil }
	var candidates []string
	s.applyConfig = func(_ context.Context, data []byte, _ bool, commit func() error) error {
		candidates = append(candidates, string(data))
		return commit()
	}
	probeCalls := 0
	s.probeWarp = func(_ context.Context, _ *warp.Device) (int64, error) {
		probeCalls++
		if probeCalls == 1 {
			return 18, nil
		}
		return 0, errors.New("probe unavailable")
	}
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	if w := call(http.MethodPost, "/api/system/warp/enable"); w.Code != http.StatusOK {
		t.Fatalf("initial enable failed: %d %s", w.Code, w.Body.String())
	}
	beforeBytes, err := os.ReadFile(filepath.Join(dir, "warp", "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	before := s.warp.Snapshot()
	s.registerWarp = func(context.Context, string) (warp.Identity, error) { return identityB, nil }
	w := call(http.MethodPost, "/api/system/warp/re-enroll")
	if w.Code == http.StatusOK {
		t.Fatalf("re-enroll unexpectedly succeeded: %s", w.Body.String())
	}
	after := s.warp.Snapshot()
	if !after.Enabled || after.Device == nil || after.Device.PrivateKey != before.Device.PrivateKey || after.Device.PublicKey != before.Device.PublicKey || after.Device.IP != before.Device.IP {
		t.Fatalf("old device was not retained: %+v", after)
	}
	afterBytes, err := os.ReadFile(filepath.Join(dir, "warp", "devices.json"))
	if err != nil || string(afterBytes) != string(beforeBytes) {
		t.Fatalf("devices file changed after failed re-enroll")
	}
	if len(candidates) < 4 || !strings.Contains(candidates[len(candidates)-1], "test-private-key-a") || strings.Contains(candidates[len(candidates)-1], "test-private-key-b") || !strings.Contains(candidates[len(candidates)-1], "type: masque") {
		t.Fatalf("rollback candidate did not restore A: %v", candidates)
	}
}

func TestWarpEnableRejectedCandidateKeepsNoDevice(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:1"), testAccounts())
	s.registerWarp = func(context.Context, string) (warp.Identity, error) {
		return warp.Identity{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.10", IPv6: "2001:db8::10"}, nil
	}
	s.applyConfig = func(context.Context, []byte, bool, func() error) error { return errors.New("candidate rejected") }
	r := httptest.NewRequest(http.MethodPost, "/api/system/warp/enable", nil)
	r.AddCookie(&http.Cookie{Name: "mv_session", Value: "test"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code == http.StatusOK {
		t.Fatalf("enable unexpectedly succeeded: %s", w.Body.String())
	}
	status := s.warp.PublicStatus()
	if status.Enabled || status.Device != nil {
		t.Fatalf("rejected candidate changed status: %+v", status)
	}
	if _, err := os.Stat(filepath.Join(dir, "warp", "devices.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("device file exists after rejected candidate: %v", err)
	}
}
