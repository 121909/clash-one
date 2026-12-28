package generator

import (
	"crypto/sha256"
	"fmt"
	"io"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
	"mihomo-verge/internal/parser"
	"mihomo-verge/internal/store"
)

// EditableFile excludes runtime-only settings, including the controller secret.
func EditableFile(p *store.Profile) ([]byte, string, error) {
	cfg, err := profileConfig(p)
	if err != nil {
		return nil, "", err
	}
	data, err := marshalConfig(cfg)
	return data, fmt.Sprintf("%x", sha256.Sum256(data)), err
}

// Keep unchanged custom blocks separate so a file round trip never applies them twice.
// A block edited in place becomes part of the file in its exact new position.
func detachBlock(rows []any, start int, block *[]string) []any {
	n := len(*block)
	if n == 0 {
		return rows
	}
	if start < 0 || start+n > len(rows) {
		*block = nil
		return rows
	}
	for i, r := range *block {
		if rows[start+i] != strings.TrimSpace(r) {
			*block = nil
			return rows
		}
	}
	return append(rows[:start], rows[start+n:]...)
}

func SaveEditableFile(p *store.Profile, text, revision string) error {
	current, rev, err := EditableFile(p)
	if err != nil {
		return err
	}
	if rev != revision {
		return fmt.Errorf("配置已更新，请重新打开文件后编辑")
	}
	var old, doc map[string]any
	if err = yaml.Unmarshal(current, &old); err != nil {
		return err
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	if err = dec.Decode(&doc); err != nil {
		return fmt.Errorf("YAML 格式错误：%w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("请只填写一份 YAML 配置")
	}
	if reflect.DeepEqual(old, doc) {
		return nil
	}
	parsed, err := parser.ParseContent(text, "")
	if err != nil || parsed.Format != "clash-yaml" {
		return fmt.Errorf("请保留有效的 proxies 节点或 proxy-providers")
	}
	next := *p
	if !reflect.DeepEqual(old["proxies"], doc["proxies"]) || !reflect.DeepEqual(old["proxy-providers"], doc["proxy-providers"]) {
		// Only replace node data. Never copy generated groups or injected rules into the source.
		source, err := parser.ParseContent(p.RawContent, "")
		if err != nil {
			return err
		}
		snapshot := source.RawYAML
		if snapshot == nil {
			snapshot = map[string]any{}
			next.UseTemplate = true
		}
		for _, key := range []string{"proxies", "proxy-providers"} {
			if value, ok := doc[key]; ok {
				snapshot[key] = value
			} else {
				delete(snapshot, key)
			}
		}
		data, err := marshalConfig(snapshot)
		if err != nil {
			return err
		}
		next.RawContent = string(data)
		next.NodeCount = len(parsed.Proxies)
		if next.SourceFormat != "merged" {
			next.SourceFormat = "clash-yaml"
		}
	}
	if rows, ok := doc["rules"].([]any); ok {
		rows = detachBlock(rows, 0, &next.PrependRules)
		at := len(rows)
		for i, row := range rows {
			r, ok := row.(string)
			if !ok {
				return fmt.Errorf("第 %d 条规则必须是字符串", i+1)
			}
			kind, _, _ := strings.Cut(r, ",")
			if isFallback(kind) {
				at = i
				break
			}
		}
		doc["rules"] = detachBlock(rows, at-len(next.AppendRules), &next.AppendRules)
	} else if _, exists := doc["rules"]; exists {
		return fmt.Errorf("rules 必须为列表")
	} else {
		next.PrependRules = nil
		next.AppendRules = nil
	}

	// Compare against the unmodified template or provider, normalizing typed Go slices.
	base, err := sourceConfig(&next)
	if err != nil {
		return err
	}
	raw, err := marshalConfig(base)
	if err != nil {
		return err
	}
	var original map[string]any
	if err = yaml.Unmarshal(raw, &original); err != nil {
		return err
	}
	edits := map[string]any{}
	for key, value := range doc {
		if key != "proxies" && !reflect.DeepEqual(value, original[key]) {
			edits[key] = value
		}
	}
	for key := range original {
		if _, ok := doc[key]; !ok && key != "proxies" {
			edits[key] = nil
		}
	}
	next.FileOverrides = ""
	if len(edits) > 0 {
		data, err := marshalConfig(edits)
		if err != nil {
			return err
		}
		next.FileOverrides = string(data)
	}
	*p = next
	return nil
}
