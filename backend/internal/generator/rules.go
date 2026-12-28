package generator

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"mihomo-verge/internal/store"
)

// RuleView exposes routing information without returning controller secrets or node credentials.
type RuleView struct {
	Revision string   `json:"revision"`
	Prepend  []string `json:"prependRules"`
	Append   []string `json:"appendRules"`
	Rules    []string `json:"rules"`
	Groups   []string `json:"groups"`
	Nodes    []string `json:"nodes"`
	Targets  []string `json:"targets"`
	Source   string   `json:"source"`
}

// AddWarpFallbackRuleView mirrors the extra outer group used by InjectWarp.
// It keeps the rules editor aligned with the active WARP-aware configuration
// without exposing any WARP device credentials.
func AddWarpFallbackRuleView(v *RuleView) {
	if v == nil {
		return
	}
	hasInner := false
	for _, group := range v.Groups {
		if group == nodeSelectGroupName {
			hasInner = true
			break
		}
	}
	if !hasInner {
		return
	}
	hasOuter := false
	for _, group := range v.Groups {
		if group == minimalFallbackGroupName {
			hasOuter = true
			break
		}
	}
	if !hasOuter {
		v.Groups = append(v.Groups, minimalFallbackGroupName)
	}
	for i, rule := range v.Rules {
		kind, _, _ := strings.Cut(rule, ",")
		if isFallback(kind) {
			v.Rules[i] = "MATCH," + minimalFallbackGroupName
			return
		}
	}
}

func ProfileRules(p *store.Profile) (RuleView, error) {
	cfg, err := baseConfig(p)
	if err != nil {
		return RuleView{}, err
	}
	v, err := ruleView(cfg, p)
	if err != nil {
		return v, err
	}
	v.Prepend = append([]string{}, p.PrependRules...)
	v.Append = append([]string{}, p.AppendRules...)
	data, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	v.Revision = fmt.Sprintf("%x", sha256.Sum256(data))
	return v, nil
}

func ruleView(cfg map[string]any, p *store.Profile) (RuleView, error) {
	v := RuleView{Source: "原始 YAML", Targets: []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS"}, Rules: []string{}}
	var base []string
	switch rows := cfg["rules"].(type) {
	case []string: // Native templates use typed slices. Imported YAML decodes as []any.
		base = rows
		v.Source = "ACL4SSR 增强版"
		switch {
		case isMinimalTemplate(p.Template) && p.UseTemplate:
			v.Source = "极简模板"
		case p.Template == store.TemplateRegionalAuto:
			v.Source = "全球地区智能分流"
		}
	case []any:
		for i, item := range rows {
			rule, ok := item.(string)
			if !ok {
				return v, fmt.Errorf("原始规则第 %d 条必须是字符串", i+1)
			}
			base = append(base, rule)
		}
	case nil:
	default:
		return v, fmt.Errorf("原始 YAML 的 rules 必须是列表")
	}
	if p.FileOverrides != "" {
		v.Source = "自定义配置"
	}
	addTarget := func(item any) {
		m, _ := item.(map[string]any)
		if name, ok := m["name"].(string); ok && name != "" {
			v.Targets = append(v.Targets, name)
		}
	}
	for _, key := range []string{"proxy-groups", "proxies"} {
		start := len(v.Targets)
		switch items := cfg[key].(type) {
		case []map[string]any:
			for _, item := range items {
				addTarget(item)
			}
		case []any:
			for _, item := range items {
				addTarget(item)
			}
		}
		if key == "proxy-groups" {
			v.Groups = v.Targets[start:]
		} else {
			v.Nodes = v.Targets[start:]
		}
	}
	// Keep appended rules reachable even when a provider supplies a catch-all.
	at := len(base)
	for i, r := range base {
		kind, _, _ := strings.Cut(r, ",")
		if isFallback(kind) {
			at = i
			break
		}
	}
	add := func(label string, rows []string) error {
		for i, r := range rows {
			r = strings.TrimSpace(r)
			kind, rest, _ := strings.Cut(r, ",")
			if strings.ContainsAny(r, "\r\n") || strings.TrimSpace(kind) == "" || strings.Count(rest, ",") < 1 || strings.HasSuffix(r, ",") || isFallback(kind) {
				return fmt.Errorf("%s第 %d 条无效，请填写类型、匹配内容和策略，不能使用兜底规则", label, i+1)
			}
			v.Rules = append(v.Rules, r)
		}
		return nil
	}
	if err := add("前置规则", p.PrependRules); err != nil {
		return v, err
	}
	v.Rules = append(v.Rules, base[:at]...)
	if err := add("后置规则", p.AppendRules); err != nil {
		return v, err
	}
	v.Rules = append(v.Rules, base[at:]...)
	return v, nil
}

func isFallback(kind string) bool {
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "MATCH", "FINAL":
		return true
	}
	return false
}
