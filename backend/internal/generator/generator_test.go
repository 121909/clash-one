package generator

import (
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"mihomo-verge/internal/store"
)

const minimalTestNodes = `proxies:
  - {name: node-b, type: socks5, server: 192.0.2.2, port: 1080}
  - {name: node-a, type: socks5, server: 192.0.2.1, port: 1080}
`

func TestGeoUpdateSources(t *testing.T) {
	const subscription = "proxies:\n  - {name: test, type: http, server: example.org, port: 80}\nrules: ['MATCH,DIRECT']\ngeox-url: {geoip: old}"
	for _, profile := range []*store.Profile{nil, {RawContent: subscription}, {RawContent: subscription, UseTemplate: true}} {
		yml, err := GenerateConfig(profile, store.DefaultSettings(), "127.0.0.1:9090")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(yml), "geo-auto-update: false") {
			t.Fatal("native auto updates must stay disabled")
		}
		for key, file := range map[string]string{"geoip": "geoip.dat", "geosite": "geosite.dat", "mmdb": "geoip.metadb", "asn": "GeoLite2-ASN.mmdb"} {
			if !strings.Contains(string(yml), key+": https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/"+file) {
				t.Errorf("missing official source for %s", key)
			}
		}
	}
}

func TestGenerateConfigACL4SSRTemplate(t *testing.T) {
	p := &store.Profile{
		ID:          "test1",
		Name:        "测试节点",
		Type:        "local",
		UseTemplate: true,
		Template:    store.TemplateACL4SSR,
		RawContent:  "vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?security=tls&sni=hk.example.com&type=ws&path=/ws#香港01",
	}
	settings := store.DefaultSettings()
	yml, err := GenerateConfig(p, settings, "127.0.0.1:9090")
	if err != nil {
		t.Fatalf("GenerateConfig failed: %v", err)
	}
	s := string(yml)
	for _, want := range []string{
		"mixed-port: 7890",
		"香港01",
		"🚀 节点选择",
		"♻️ 自动选择",
		"🤖 AI 服务",
		"🐱 GitHub",
		"🛑 全球拦截",
		"GEOSITE,category-ads-all,🛑 全球拦截",
		"GEOSITE,github,🐱 GitHub",
		"GEOSITE,cn,🎯 全球直连",
		"nameserver-policy:",
		"proxy-server-nameserver:",
		"external-controller: 127.0.0.1:9090",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("expected generated YAML to contain %q", want)
		}
	}
	for _, forbidden := range []string{
		"global-client-fingerprint",
		"🇭🇰 香港节点",
		"type: direct",
	} {
		if strings.Contains(s, forbidden) {
			t.Errorf("expected generated YAML NOT to contain %q", forbidden)
		}
	}
}

func TestGenerateConfigRegionalAutoTemplate(t *testing.T) {
	p := &store.Profile{
		ID:          "test2",
		Name:        "多地区节点",
		Type:        "local",
		UseTemplate: true,
		Template:    store.TemplateRegionalAuto,
		RawContent: strings.Join([]string{
			"vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?security=tls#香港01",
			"vless://11111111-2222-3333-4444-555555555555@nz.example.com:443?security=tls#新西兰01",
		}, "\n"),
	}
	settings := store.DefaultSettings()
	yml, err := GenerateConfig(p, settings, "127.0.0.1:9090")
	if err != nil {
		t.Fatalf("GenerateConfig failed: %v", err)
	}
	s := string(yml)
	for _, want := range []string{
		"🇭🇰 香港节点",
		"🌐 其它地区",
		"📋 全部节点",
		"exclude-filter:",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("expected regional YAML to contain %q", want)
		}
	}
	// 新西兰01 must NOT be misclassified into Singapore, and empty regions should be omitted
	for _, forbidden := range []string{
		"🇸🇬 新加坡节点",
		"🇯🇵 日本节点",
		"🇹🇼 台湾节点",
	} {
		if strings.Contains(s, forbidden) {
			t.Errorf("expected regional YAML NOT to contain empty/misclassified group %q", forbidden)
		}
	}
}

func TestGenerateConfigMinimalTemplate(t *testing.T) {
	for _, tc := range []struct {
		name, raw, template, typ, strategy string
	}{
		{"fallback", minimalTestNodes, store.TemplateMinimalFallback, "fallback", ""},
		{"legacy fallback", minimalTestNodes, store.TemplateMinimal, "fallback", ""},
		{"load balance", minimalTestNodes, store.TemplateMinimalLoadBalance, "load-balance", "round-robin"},
		{"random compatibility alias", minimalTestNodes, store.TemplateMinimalRandom, "load-balance", "round-robin"},
		{"fallback without nodes", "", store.TemplateMinimalFallback, "fallback", ""},
		{"load balance without nodes", "proxy-providers: {}", store.TemplateMinimalLoadBalance, "load-balance", "round-robin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &store.Profile{RawContent: tc.raw, UseTemplate: true, Template: tc.template}
			data, err := GenerateConfig(p, store.DefaultSettings(), "127.0.0.1:9090")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Proxies []struct{ Name string }
				Groups  []struct {
					Name, Type, URL string
					Interval        int
					Proxies         []string
					Strategy        string
					IncludeAll      *bool `yaml:"include-all"`
				} `yaml:"proxy-groups"`
				Rules []string
			}
			if err := yaml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, proxy := range doc.Proxies {
				names = append(names, proxy.Name)
			}
			wantNodes := []string{"node-b", "node-a"}
			if tc.raw == "" || tc.raw == "proxy-providers: {}" {
				wantNodes = nil
			}
			if !slices.Equal(names, wantNodes) {
				t.Fatalf("proxies = %q, want %q", names, wantNodes)
			}
			if len(doc.Groups) != 1 {
				t.Fatalf("expected exactly one group, got %+v", doc.Groups)
			}
			group := doc.Groups[0]
			wantMembers := []string{"node-b", "node-a"}
			if tc.raw == "" || tc.raw == "proxy-providers: {}" {
				wantMembers = []string{"DIRECT"}
			}
			if group.Name != "🚀 节点选择" || group.Type != tc.typ || group.IncludeAll != nil || !slices.Equal(group.Proxies, wantMembers) {
				t.Errorf("unexpected minimal group: %+v", group)
			}
			if group.URL != "https://www.gstatic.com/generate_204" || group.Interval != 300 || group.Strategy != tc.strategy {
				t.Errorf("unexpected health check/strategy: %+v", group)
			}
			if !slices.Equal(doc.Rules, buildMinimalRules(true)) || !slices.Contains(doc.Rules, "MATCH,🚀 节点选择") {
				t.Fatalf("unexpected minimal rules: %q", doc.Rules)
			}
			for _, rule := range doc.Rules {
				if strings.Contains(rule, "🎯 全球直连") || strings.HasPrefix(rule, "GEOSITE,cn,") || strings.HasPrefix(rule, "GEOIP,cn,") {
					t.Errorf("unexpected direct rule: %q", rule)
				}
			}
		})
	}
}

func TestGenerateConfigMinimalTemplateDisabled(t *testing.T) {
	for _, tc := range []struct{ name, raw, match string }{
		{"original YAML", minimalTestNodes + "rules: ['MATCH,DIRECT']\n", "MATCH,DIRECT"},
		{"node link", "socks5://192.0.2.1:1080#node", "MATCH,🐟 漏网之鱼"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &store.Profile{RawContent: tc.raw, Template: store.TemplateMinimal}
			data, err := GenerateConfig(p, store.DefaultSettings(), "127.0.0.1:9090")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), tc.match) || strings.Contains(string(data), "⚡ 故障转移") {
				t.Fatal("disabled minimal template changed the original routing")
			}
		})
	}
}
