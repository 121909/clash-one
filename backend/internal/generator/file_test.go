package generator

import (
	"slices"
	"strings"
	"testing"

	"mihomo-verge/internal/store"
)

func TestEditableFileSingleNode(t *testing.T) {
	const raw = "proxies:\n  - {name: home, type: socks5, server: 192.0.2.1, port: 1080}\nrules: ['MATCH,DIRECT']\n"
	for _, template := range []string{store.TemplateACL4SSR, store.TemplateRegionalAuto} {
		p := store.Profile{RawContent: raw, UseTemplate: true, Template: template, PrependRules: []string{"DOMAIN,first.example,DIRECT"}, AppendRules: []string{"DOMAIN,last.example,REJECT"}}
		data, rev, err := EditableFile(&p)
		if err != nil {
			t.Fatal(err)
		}
		view, err := ProfileRules(&p)
		if err != nil || len(view.Groups) < 10 || len(view.Nodes) != 1 || len(view.Rules) != len(buildNativeRules(true))+2 {
			t.Fatalf("%+v %v", view, err)
		}
		for _, name := range view.Groups {
			if !strings.Contains(string(data), name) {
				t.Fatalf("missing %s", name)
			}
		}
		edited := strings.ReplaceAll(string(data), "🚀 节点选择", "自定义选择")
		edited = strings.Replace(edited, "GEOSITE,private,DIRECT", "DOMAIN,changed.example,自定义选择", 1)
		if err := SaveEditableFile(&p, edited, rev); err != nil {
			t.Fatal(err)
		}
		if p.RawContent != raw || len(p.PrependRules) != 1 || len(p.AppendRules) != 1 {
			t.Fatal("source or custom rules overwritten")
		}
		if err := SaveEditableFile(&p, edited, rev); err == nil {
			t.Fatal("stale edit accepted")
		}
		p.RawContent = strings.Replace(raw, "home", "other", 1)
		view, err = ProfileRules(&p)
		if err != nil || view.Groups[0] != "自定义选择" || view.Nodes[0] != "other" {
			t.Fatalf("%+v %v", view, err)
		}
		y, err := GenerateConfig(&p, store.DefaultSettings(), "127.0.0.1:9090")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"first.example", "last.example", "changed.example"} {
			if strings.Count(string(y), s) != 1 {
				t.Fatalf("missing or duplicated %s", s)
			}
		}
	}
}

func TestEditableFileMinimalTemplate(t *testing.T) {
	p := store.Profile{RawContent: minimalTestNodes, UseTemplate: true, Template: store.TemplateMinimal, AppendRules: []string{"DOMAIN,last.example,REJECT"}}
	data, rev, err := EditableFile(&p)
	if err != nil {
		t.Fatal(err)
	}
	const editedRule = "DOMAIN,local.example,DIRECT"
	edited := strings.Replace(string(data), "GEOSITE,private,DIRECT", editedRule, 1)
	if err := SaveEditableFile(&p, edited, rev); err != nil {
		t.Fatal(err)
	}
	view, err := ProfileRules(&p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(view.Groups, []string{"🚀 节点选择"}) || !slices.Equal(view.Nodes, []string{"node-b", "node-a"}) {
		t.Fatalf("unexpected groups or nodes: %+v", view)
	}
	want := buildMinimalRules(true)
	want[0] = editedRule
	want = slices.Insert(want, len(want)-1, "DOMAIN,last.example,REJECT")
	if !slices.Equal(view.Rules, want) || p.RawContent != minimalTestNodes || len(p.AppendRules) != 1 {
		t.Fatalf("unexpected rules after saving: %q", view.Rules)
	}
}
