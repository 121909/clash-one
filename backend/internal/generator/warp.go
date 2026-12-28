package generator

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const warpProxyName = "🛡️ WARP"

type WarpDevice struct {
	Name       string
	PrivateKey string
	PublicKey  string
	IP         string
	IPv6       string
	Server     string
	Port       int
	Network    string
}

func InjectWarp(data []byte, enabled bool, device *WarpDevice, standby bool) ([]byte, error) {
	if !enabled || device == nil {
		return data, nil
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析最终配置失败: %w", err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	proxy := map[string]any{
		"name": warpProxyName, "type": "masque", "server": device.Server, "port": device.Port,
		"private-key": device.PrivateKey, "public-key": device.PublicKey, "ip": device.IP,
		"ipv6": device.IPv6, "mtu": 1280, "udp": true, "sni": "consumer-masque.cloudflareclient.com",
		"remote-dns-resolve": true, "dns": []string{"1.1.1.1", "1.0.0.1"},
	}
	if device.Network == "h2" {
		proxy["network"] = "h2"
	} else {
		proxy["congestion-controller"] = "bbr"
		proxy["bbr-profile"] = "standard"
	}
	var proxies []any
	if rows, ok := cfg["proxies"].([]any); ok {
		proxies = rows
	} else if rows, ok := cfg["proxies"].([]map[string]any); ok {
		for _, row := range rows {
			proxies = append(proxies, row)
		}
	}
	filtered := make([]any, 0, len(proxies)+1)
	filtered = append(filtered, proxy)
	for _, row := range proxies {
		m, ok := row.(map[string]any)
		if ok && m["name"] == warpProxyName {
			continue
		}
		filtered = append(filtered, row)
	}
	cfg["proxies"] = filtered

	groups, _ := cfg["proxy-groups"].([]any)
	if nextGroups, ok := injectWarpMinimalGroup(groups, cfg); ok {
		cfg["proxy-groups"] = nextGroups
		return marshalConfig(cfg)
	}
	foundSelect := false
	for _, row := range groups {
		m, ok := row.(map[string]any)
		if !ok || m["name"] != "🚀 节点选择" {
			continue
		}
		foundSelect = true
		m["proxies"] = prependUnique(m["proxies"], warpProxyName)
		if standby {
			m["proxies"] = []any{warpProxyName, "DIRECT"}
		}
	}
	if standby {
		if !foundSelect {
			groups = append([]any{map[string]any{"name": "🚀 节点选择", "type": "select", "proxies": []any{warpProxyName, "DIRECT"}}}, groups...)
		}
		foundFish := false
		for _, row := range groups {
			m, ok := row.(map[string]any)
			if ok && m["name"] == "🐟 漏网之鱼" {
				foundFish = true
				m["proxies"] = []any{"🚀 节点选择", "DIRECT"}
			}
		}
		if !foundFish {
			groups = append(groups, map[string]any{"name": "🐟 漏网之鱼", "type": "select", "proxies": []any{"🚀 节点选择", "DIRECT"}})
		}
		if rows, ok := cfg["rules"].([]any); ok && len(rows) > 0 {
			if text, ok := rows[len(rows)-1].(string); ok && strings.EqualFold(text, "MATCH,DIRECT") {
				rows[len(rows)-1] = "MATCH,🚀 节点选择"
			}
		}
	} else if !foundSelect {
		groups = append(groups, map[string]any{"name": "🛡️ WARP 节点", "type": "select", "proxies": []any{warpProxyName}})
	}
	cfg["proxy-groups"] = groups
	return marshalConfig(cfg)
}

func injectWarpMinimalGroup(groups []any, cfg map[string]any) ([]any, bool) {
	var minimal map[string]any
	var outer map[string]any
	for _, row := range groups {
		group, ok := row.(map[string]any)
		if !ok {
			continue
		}
		if group["name"] == nodeSelectGroupName && (group["type"] == "fallback" || group["type"] == "load-balance") {
			minimal = group
		}
		if group["name"] == minimalFallbackGroupName && group["type"] == "fallback" {
			outer = group
		}
	}
	if minimal == nil {
		return groups, false
	}
	members, _ := minimal["proxies"].([]any)
	// Keep WARP out of the inner node group. Older generated configs put it
	// there, so remove it while upgrading the shape in place.
	minimal["proxies"] = slices.DeleteFunc(members, func(member any) bool { return member == warpProxyName })
	if outer == nil {
		outer = map[string]any{
			"name":     minimalFallbackGroupName,
			"type":     "fallback",
			"proxies":  []any{nodeSelectGroupName, warpProxyName},
			"url":      "https://www.gstatic.com/generate_204",
			"interval": 300,
		}
		groups = append(groups, outer)
	} else {
		outer["proxies"] = []any{nodeSelectGroupName, warpProxyName}
	}
	setMinimalMatchRule(cfg)
	return groups, true
}

func setMinimalMatchRule(cfg map[string]any) {
	rows, ok := cfg["rules"].([]any)
	if !ok {
		return
	}
	want := "MATCH," + minimalFallbackGroupName
	for _, row := range rows {
		if text, ok := row.(string); ok && strings.EqualFold(text, want) {
			return
		}
	}
	for i, row := range rows {
		if text, ok := row.(string); ok {
			kind, _, _ := strings.Cut(text, ",")
			if strings.EqualFold(strings.TrimSpace(kind), "MATCH") || strings.EqualFold(strings.TrimSpace(kind), "FINAL") {
				rows[i] = want
				return
			}
		}
	}
	rows = append(rows, want)
	cfg["rules"] = rows
}

func prependUnique(value any, name string) []any {
	out := []any{name}
	seen := map[string]bool{name: true}
	if rows, ok := value.([]any); ok {
		for _, row := range rows {
			text, ok := row.(string)
			if ok && !seen[text] {
				out = append(out, text)
				seen[text] = true
			}
		}
	}
	return out
}

func RedactWarp(data []byte) ([]byte, error) {
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if rows, ok := cfg["proxies"].([]any); ok {
		for _, row := range rows {
			if m, ok := row.(map[string]any); ok && m["name"] == warpProxyName {
				m["private-key"] = "***"
			}
		}
	}
	return marshalConfig(cfg)
}
