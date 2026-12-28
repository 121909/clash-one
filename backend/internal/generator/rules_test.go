package generator

import (
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
	"mihomo-verge/internal/store"
)

func TestProfileRuleParity(t *testing.T) {
	const single = "proxies:\n  - {name: home, type: socks5, server: 192.0.2.1, port: 1080}\nrules:\n  - MATCH,DIRECT\n"
	const first = "DOMAIN,first.example,DIRECT"
	const last = "DOMAIN,last.example,REJECT"
	for _, tc := range []struct {
		name, raw, template string
		native              bool
	}{
		{"local", "socks5://192.0.2.1:1080#home", "", true},
		{"single", single, store.TemplateACL4SSR, true},
		{"multi", "socks5://192.0.2.1:1080#a\nsocks5://192.0.2.2:1080#b", store.TemplateRegionalAuto, true},
		{"original", single, "", false},
		{"no fallback", single[:len(single)-len("  - MATCH,DIRECT\n")] + "  - DOMAIN,example.org,DIRECT\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := store.Profile{RawContent: tc.raw, UseTemplate: tc.template != "", Template: tc.template}
			for _, custom := range []bool{false, true} {
				if custom {
					p.PrependRules = []string{first}
					p.AppendRules = []string{last}
				}
				v, err := ProfileRules(&p)
				if err != nil {
					t.Fatal(err)
				}
				data, err := GenerateConfig(&p, store.DefaultSettings(), "127.0.0.1:9090")
				if err != nil {
					t.Fatal(err)
				}
				var doc struct{ Rules []string }
				if err := yaml.Unmarshal(data, &doc); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(doc.Rules, v.Rules) {
					t.Fatal("preview differs from generated config")
				}
				if tc.native && !custom && !slices.Equal(v.Rules, buildNativeRules(true)) {
					t.Fatal("incomplete template")
				}
				if custom {
					idx := len(v.Rules) - 2
					if tc.name == "no fallback" {
						idx++
					}
					if v.Rules[0] != first || v.Rules[idx] != last {
						t.Fatal(v.Rules)
					}
				}
			}
		})
	}
	for _, bad := range []string{"MATCH,DIRECT", "FINAL,DIRECT", "DOMAIN,example.org,DIRECT\nMATCH,REJECT", "garbage"} {
		if _, err := ProfileRules(&store.Profile{RawContent: single, AppendRules: []string{bad}}); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
