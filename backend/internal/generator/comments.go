package generator

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"strconv"
)

// Store comments separately from the generated file. This avoids freezing
// subscription nodes or injecting comments into the runtime configuration.
func walkComments(n *yaml.Node, path string, visit func(string, *yaml.Node)) {
	visit(path, n)
	switch n.Kind {
	case yaml.DocumentNode:
		for _, child := range n.Content {
			walkComments(child, path+"/doc", visit)
		}
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			child := path + "/" + strconv.Quote(key.Value)
			visit(child+"/key", key)
			walkComments(n.Content[i+1], child, visit)
		}
	case yaml.SequenceNode:
		seen := map[string]int{}
		for i, item := range n.Content {
			// Match named nodes/groups and scalar rules even if their order changes.
			id := strconv.Itoa(i)
			switch item.Kind {
			case yaml.MappingNode:
				for j := 0; j < len(item.Content); j += 2 {
					if item.Content[j].Value == "name" {
						id = "name:" + strconv.Quote(item.Content[j+1].Value)
						break
					}
				}
			case yaml.ScalarNode:
				id = "row:" + strconv.Quote(item.Value)
			}
			seen[id]++
			walkComments(item, fmt.Sprintf("%s/%s/%d", path, id, seen[id]), visit)
		}
	}
}

func readComments(data []byte) (map[string][3]string, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	var comments map[string][3]string
	walkComments(&root, "", func(path string, n *yaml.Node) {
		fields := [3]string{n.HeadComment, n.LineComment, n.FootComment}
		if fields != [3]string{} {
			if comments == nil {
				comments = make(map[string][3]string)
			}
			comments[path] = fields
		}
	})
	return comments, nil
}

func applyComments(data []byte, comments map[string][3]string) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	walkComments(&root, "", func(path string, n *yaml.Node) {
		if c, ok := comments[path]; ok {
			n.HeadComment, n.LineComment, n.FootComment = c[0], c[1], c[2]
		}
	})
	out, err := yaml.Marshal(&root)
	return unescapeEmojiYAML(out), err
}
