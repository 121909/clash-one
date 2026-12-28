package warp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorePermissionsAndPublicStatus(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(State{Enabled: true, Device: &Device{Name: "test", PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.1", IPv6: "2001:db8::1", Server: "192.0.2.2", Port: 4443, Network: "h3"}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "warp"))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("warp directory mode: %v %v", info.Mode().Perm(), err)
	}
	info, err = os.Stat(filepath.Join(dir, "warp", "devices.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("devices mode: %v %v", info.Mode().Perm(), err)
	}
	status := s.PublicStatus()
	if status.Device == nil || status.Device.Name != "test" {
		t.Fatal("missing public device")
	}
	b, _ := json.Marshal(status)
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "public-key") {
		t.Fatal("public status leaked credential")
	}
	reloaded, err := Open(dir)
	if err != nil || !reloaded.Snapshot().Enabled {
		t.Fatal("reload failed")
	}
}
