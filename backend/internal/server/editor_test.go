package server

import (
	"context"
	"encoding/json"
	"fmt"
	"mihomo-verge/internal/mihomo"
	"mihomo-verge/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEditorConflictAndPortValidation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, mihomo.NewManager("", dir, "127.0.0.1:9090"), testAccounts())
	applies := 0
	s.applyConfig = func(_ context.Context, _ []byte, _ bool, commit func() error) error { applies++; return commit() }
	h := authenticated(s)
	call := func(method, path, body string, status int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/"+path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s expected %d, got %d", path, status, w.Code)
		}
		var reply map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	res := call("POST", "profiles", `{"name":"test","type":"local","rawContent":"socks5://192.0.2.1:1080#home","useTemplate":true}`, 200)
	path := "profiles/" + res["profile"].(map[string]any)["id"].(string)
	read := func() map[string]any { return call("GET", path+"/yaml?rules=1", "", 200) }
	rev := read()["revision"].(string)
	write := func(token string, status int) {
		call("PUT", path, fmt.Sprintf(`{"ruleRevision":%q,"prependRules":["DOMAIN,a.example,DIRECT"],"appendRules":[]}`, token), status)
	}
	write(rev, 200)
	n := applies
	call("PUT", path, fmt.Sprintf(`{"ruleRevision":%q,"prependRules":[],"appendRules":["DOMAIN,b.example,REJECT"]}`, rev), 409)
	write("", 409)
	latest := read()
	if latest["revision"] == rev || len(latest["prependRules"].([]any)) != 1 || len(latest["appendRules"].([]any)) != 0 {
		t.Fatal("stale write changed rules")
	}
	original := st.GetSettings().MixedPort
	for _, port := range []int{-1, 0, 65536, 70000} {
		call("PUT", "settings", fmt.Sprintf(`{"mixedPort":%d}`, port), 400)
	}
	if applies != n || st.GetSettings().MixedPort != original {
		t.Fatal("rejected write reached runtime or store")
	}
	for _, port := range []int{1, 65535} {
		call("PUT", "settings", fmt.Sprintf(`{"mixedPort":%d}`, port), 200)
		if st.GetSettings().MixedPort != port {
			t.Fatal("valid port not applied")
		}
	}
	call("PATCH", "settings/updates", `{"geoDays":2,"geoTime":"04:00"}`, 200)
}
