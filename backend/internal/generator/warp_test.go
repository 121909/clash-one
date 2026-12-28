package generator

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"mihomo-verge/internal/store"
)

func TestInjectWarpAndRedact(t *testing.T) {
	base := []byte("proxies:\n  - name: node\n    type: socks5\n    server: 192.0.2.1\n    port: 1080\nproxy-groups:\n  - name: 🚀 节点选择\n    type: select\n    proxies: [DIRECT]\nrules:\n  - MATCH,DIRECT\n")
	dev := &WarpDevice{Name: "WARP", PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.2", IPv6: "2001:db8::2", Server: "162.159.198.1", Port: 4443, Network: "h3"}
	out, err := InjectWarp(base, true, dev, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "type: masque") || !strings.Contains(string(out), "congestion-controller: bbr") || !strings.Contains(string(out), "MATCH,🚀 节点选择") {
		t.Fatal("H3 or standby injection missing")
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	redacted, err := RedactWarp(out)
	if err != nil || strings.Contains(string(redacted), "test-private-key") || !strings.Contains(string(redacted), "***") {
		t.Fatal("redaction failed")
	}
	h2, err := InjectWarp(base, true, &WarpDevice{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.2", IPv6: "2001:db8::2", Server: "162.159.198.3", Port: 443, Network: "h2"}, false)
	if err != nil || !strings.Contains(string(h2), "network: h2") {
		t.Fatal("H2 injection missing")
	}
	disabled, err := InjectWarp(base, false, dev, true)
	if err != nil || string(disabled) != string(base) {
		t.Fatal("disabled should preserve bytes")
	}
}

func TestInjectWarpAddsDistinctGroup(t *testing.T) {
	base := []byte("proxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n")
	out, err := InjectWarp(base, true, &WarpDevice{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.2", IPv6: "2001:db8::2", Server: "162.159.198.1", Port: 4443}, false)
	if err != nil || !strings.Contains(string(out), "🛡️ WARP 节点") {
		t.Fatal("distinct WARP group missing")
	}
}

func TestInjectWarpMinimalFallback(t *testing.T) {
	dev := &WarpDevice{PrivateKey: "test-private-key", PublicKey: "test-public-key", IP: "192.0.2.2", IPv6: "2001:db8::2", Server: "162.159.198.1", Port: 4443}
	for _, tc := range []struct {
		name, raw, template, typ   string
		proxyCount                 int
		innerMembers, outerMembers []string
	}{
		{"fallback with nodes", minimalTestNodes, store.TemplateMinimalFallback, "fallback", 3, []string{"node-b", "node-a"}, []string{"🚀 节点选择", "🛡️ WARP"}},
		{"load balance with nodes", minimalTestNodes, store.TemplateMinimalLoadBalance, "load-balance", 3, []string{"node-b", "node-a"}, []string{"🚀 节点选择", "🛡️ WARP"}},
		{"fallback with no nodes", "", store.TemplateMinimalFallback, "fallback", 1, []string{"DIRECT"}, []string{"🚀 节点选择", "🛡️ WARP"}},
		{"load balance with no nodes", "", store.TemplateMinimalLoadBalance, "load-balance", 1, []string{"DIRECT"}, []string{"🚀 节点选择", "🛡️ WARP"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &store.Profile{RawContent: tc.raw, UseTemplate: true, Template: tc.template}
			base, err := GenerateConfig(p, store.DefaultSettings(), "127.0.0.1:9090")
			if err != nil {
				t.Fatal(err)
			}
			disabled, err := InjectWarp(base, false, dev, false)
			if err != nil || !bytes.Equal(disabled, base) {
				t.Fatalf("disabled WARP changed the config: %v", err)
			}
			out, err := InjectWarp(base, true, dev, false)
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Proxies []struct{ Name, Type string }
				Groups  []struct {
					Name, Type string
					Proxies    []string
				} `yaml:"proxy-groups"`
				Rules []string
			}
			if err := yaml.Unmarshal(out, &doc); err != nil {
				t.Fatal(err)
			}
			if len(doc.Proxies) != tc.proxyCount || doc.Proxies[0].Name != "🛡️ WARP" || doc.Proxies[0].Type != "masque" {
				t.Fatalf("unexpected proxies after injection: %+v", doc.Proxies)
			}
			if len(doc.Groups) != 2 {
				t.Fatalf("unexpected groups after injection: %+v", doc.Groups)
			}
			if group := doc.Groups[0]; group.Name != "🚀 节点选择" || group.Type != tc.typ || !slices.Equal(group.Proxies, tc.innerMembers) {
				t.Errorf("unexpected minimal group: %+v", group)
			}
			if group := doc.Groups[1]; group.Name != "⚡ 故障转移" || group.Type != "fallback" || !slices.Equal(group.Proxies, tc.outerMembers) {
				t.Errorf("unexpected outer fallback group: %+v", group)
			}
			if !slices.Equal(doc.Rules, append(buildMinimalRules(true)[:len(buildMinimalRules(true))-1], "MATCH,⚡ 故障转移")) {
				t.Errorf("injection changed rules: %q", doc.Rules)
			}
			repeated, err := InjectWarp(out, true, dev, false)
			if err != nil || !bytes.Equal(repeated, out) {
				t.Fatalf("repeated injection changed the config: %v", err)
			}
			redacted, err := RedactWarp(out)
			if err != nil || bytes.Contains(redacted, []byte("test-private-key")) || !bytes.Contains(redacted, []byte("private-key: '***'")) {
				t.Fatalf("redaction failed: %v", err)
			}
		})
	}
}
