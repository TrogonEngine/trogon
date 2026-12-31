package usd

import (
	"errors"
	"path"
	"strings"
)

// Keep the author of every surviving item. Two list edits on different
// layers can mention the same relative asset, with different resolutions.
type entry struct {
	Item
	author opinion
}

// Path lists are stored in source namespace. Translate them before applying
// edits so a local delete can match a target supplied by a reference.
func (s opinion) target(target string) (string, error) {
	if len(target) > 4096 {
		return "", errors.New("oversized USD target")
	}
	if !strings.HasPrefix(target, "/") {
		owner := s.prim.Path
		if strings.Contains(owner, "{") {
			parts := strings.Split(owner, "/")
			clean := parts[:0]
			for _, p := range parts {
				if !strings.HasPrefix(p, "{") {
					clean = append(clean, p)
				}
			}
			owner = strings.Join(clean, "/")
		}
		if strings.HasPrefix(target, ".") && !strings.HasPrefix(target, "..") && !strings.HasPrefix(target, "./") {
			target = owner + target
		} else {
			target = path.Join(owner, target)
		}
	}
	if s.from != "" {
		suffix, ok := strings.CutPrefix(target, s.from)
		if !ok || len(suffix) > 0 && suffix[0] != '/' && suffix[0] != '.' {
			// A reference does not bring in siblings of its source root.
			return "", nil
		}
		target = s.to + suffix
	}
	return target, nil
}

func (c *composer) list(specs group, key string, targets bool) ([]entry, error) {
	return c.editList(nil, specs, key, targets)
}

func (c *composer) editList(list []entry, specs group, key string, targets bool) ([]entry, error) {
	for i := len(specs) - 1; i >= 0; i-- {
		s := specs[i]
		edits := s.prim.Fields[key].Edits
		if len(edits) == 0 {
			continue
		}
		for _, op := range []string{"", "delete", "add", "prepend", "append", "reorder"} {
			for _, e := range edits {
				if e.Op != op {
					continue
				}
				if err := c.spend(len(list) + len(e.Items) + 1); err != nil {
					return nil, err
				}
				if op == "" {
					list = nil
				}
				items := make([]entry, 0, len(e.Items))
				seen := make(map[Item]bool, len(e.Items))
				for _, item := range e.Items {
					if targets {
						t, err := s.target(item.Target)
						if err != nil {
							return nil, err
						}
						if t == "" {
							continue
						}
						item.Target = t
					}
					if !seen[item] {
						items = append(items, entry{item, s})
						seen[item] = true
					}
				}
				switch op {
				case "reorder":
					// Each named item moves with its following unlisted items.
					groups := map[Item][]entry{}
					var part []entry
					for j, row := range list {
						if seen[row.Item] {
							if part == nil {
								list = list[:j]
							}
							part = []entry{row}
						} else if part != nil {
							part = append(part, row)
						}
						if part != nil {
							groups[part[0].Item] = part
						}
					}
					for _, v := range items {
						list = append(list, groups[v.Item]...)
					}
				case "add":
					for _, v := range list {
						delete(seen, v.Item)
					}
					for _, v := range items {
						if seen[v.Item] {
							list = append(list, v)
						}
					}
				default:
					kept := list[:0]
					for _, v := range list {
						if !seen[v.Item] {
							kept = append(kept, v)
						}
					}
					switch op {
					case "delete":
						list = kept
					case "prepend":
						list = append(items, kept...)
					default:
						list = append(kept, items...)
					}
				}
			}
		}
	}
	return list, nil
}
