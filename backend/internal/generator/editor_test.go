package generator

import (
	"mihomo-verge/internal/store"
	"slices"
	"strings"
	"testing"
)

func TestEditableCommentsAndManagedFields(t *testing.T) {
	p := store.Profile{RawContent: "mixed-port: 9999\nsecret: not-runtime\nproxies: [{name: home, type: socks5, server: 192.0.2.1, port: 1080}]\nrules: ['MATCH,DIRECT']"}
	y, rev, err := EditableFile(&p)
	if err != nil || strings.Contains(string(y), "mixed-port") || strings.Contains(string(y), "secret:") {
		t.Fatal("managed keys visible", err)
	}
	for _, key := range managedKeys {
		if err := SaveEditableFile(&p, key+": 15555\n"+string(y), rev); err == nil || !strings.Contains(err.Error(), key) {
			t.Fatal(key)
		}
	}
	edit := "# 顶部备注\n" + strings.Replace(string(y), "port: 1080", "port: 1080 # 端口", 1)
	edit = strings.Replace(edit, "MATCH,DIRECT", "MATCH,DIRECT # 兜底", 1)
	if err := SaveEditableFile(&p, edit, rev); err != nil {
		t.Fatal(err)
	}
	p.PrependRules = []string{"DOMAIN,added.example,DIRECT"}
	data, newRev, err := EditableFile(&p)
	if err != nil || newRev == rev {
		t.Fatal(err)
	}
	for _, s := range []string{"# 顶部备注", "port: 1080 # 端口", "MATCH,DIRECT # 兜底"} {
		if !strings.Contains(string(data), s) {
			t.Fatalf("missing %s in %s", s, data)
		}
	}
	if err := SaveEditableFile(&p, strings.Replace(string(data), "# 顶部备注", "", 1), newRev); err != nil {
		t.Fatal(err)
	}
	data, _, _ = EditableFile(&p)
	if strings.Contains(string(data), "顶部备注") {
		t.Fatal("removed comment restored")
	}
}
func TestFileRetainsCustomSections(t *testing.T) {
	p := store.Profile{RawContent: "socks5://192.0.2.1:1080#node", UseTemplate: true, PrependRules: []string{"DOMAIN,a.example,DIRECT", "DOMAIN,b.example,REJECT"}, AppendRules: []string{"DOMAIN,c.example,DIRECT", "DOMAIN,d.example,REJECT"}}
	y, rev, err := EditableFile(&p)
	if err != nil {
		t.Fatal(err)
	}
	edit := strings.NewReplacer("a.example", "aa.example", "d.example", "dd.example", "GEOSITE,private,DIRECT", "DOMAIN,ordinary.example,DIRECT").Replace(string(y))
	if err := SaveEditableFile(&p, edit, rev); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.PrependRules, []string{"DOMAIN,aa.example,DIRECT", "DOMAIN,b.example,REJECT"}) || !slices.Equal(p.AppendRules, []string{"DOMAIN,c.example,DIRECT", "DOMAIN,dd.example,REJECT"}) {
		t.Fatal("lost custom block")
	}
	p.Template = store.TemplateRegionalAuto
	p.FileOverrides = ""
	v, err := ProfileRules(&p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Rules[:2], p.PrependRules) || !slices.Equal(v.Rules[len(v.Rules)-3:len(v.Rules)-1], p.AppendRules) {
		t.Fatal("wrong order after switching template")
	}
	y, rev, _ = EditableFile(&p)
	edit = strings.Replace(string(y), "    - DOMAIN,b.example,REJECT\n", "", 1)
	if err := SaveEditableFile(&p, edit, rev); err != nil || len(p.PrependRules) != 1 || len(p.AppendRules) != 2 {
		t.Fatal("delete one rule", err)
	}
}
