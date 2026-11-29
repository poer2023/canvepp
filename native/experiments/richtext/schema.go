// Package richtext contains the R-1 experiment for NSGo 0.2.0.
package richtext

import (
	"fmt"
	"slices"

	rich "github.com/nsgo-dev/nsgo/base/richeditor"
)

func noteExtensions() []rich.Extension {
	allowed := []string{"document", "paragraph", "heading", "text", "bulletList", "orderedList", "listItem",
		"taskList", "taskItem", "bold", "italic", "strike", "code", "link", "history"}
	kit := rich.StarterKit(rich.StarterOptions{Levels: []int{1, 2, 3}, NoTypography: true, NoTrailingNode: true, NoGapCursor: true})
	kit = slices.DeleteFunc(kit, func(e rich.Extension) bool { return !slices.Contains(allowed, e.Name) })
	for i := range kit {
		if kit[i].Name == "heading" {
			kit[i].Nodes[0].Attrs[0].Validate = func(value any) error {
				switch value {
				case 1.0, 2.0, 3.0:
					return nil
				default:
					return fmt.Errorf("heading level outside 1–3: %v", value)
				}
			}
		}
	}
	return append(kit, rich.Extension{Name: "noteDepth", Plugins: func(*rich.Schema) []*rich.Plugin {
		return []*rich.Plugin{{Key: "noteDepth", FilterTransaction: func(tr *rich.Transaction, _ *rich.State) bool {
			return !tr.DocChanged() || withinListDepth(tr.Doc, 0)
		}}}
	}})
}

func withinListDepth(node *rich.Node, depth int) bool {
	switch node.Type.Name {
	case "bulletList", "orderedList", "taskList":
		depth++
		if depth > 2 {
			return false
		}
	}
	for _, child := range node.Content.Content {
		if !withinListDepth(child, depth) {
			return false
		}
	}
	return true
}

func parseNote(schema *rich.Schema, markdown string) (*rich.Node, error) {
	doc, err := rich.ParseMarkdown(schema, markdown)
	if err != nil {
		return nil, err
	}
	if err := doc.Check(); err != nil {
		return nil, err
	}
	if !withinListDepth(doc, 0) {
		return nil, fmt.Errorf("list nesting exceeds one level")
	}
	return doc, nil
}

func newSession(markdown string, shortcut func(string)) (*rich.Session, error) {
	extensions := noteExtensions()
	if shortcut != nil {
		handle := func(event string) rich.Command {
			return func(_ *rich.State, dispatch func(*rich.Transaction)) bool {
				if dispatch != nil {
					shortcut(event)
				}
				return true
			}
		}
		extensions = append(extensions, rich.Extension{Name: "hostShortcuts", Keys: func(*rich.Schema) map[string]rich.Command {
			return map[string]rich.Command{"Escape": handle("Esc"), "Mod-Enter": handle("Mod+Enter")}
		}})
	}
	session, err := rich.NewSession(rich.SessionConfig{Extensions: extensions, Markdown: markdown})
	if err != nil {
		return nil, err
	}
	if !withinListDepth(session.State().Doc, 0) {
		return nil, fmt.Errorf("list nesting exceeds one level")
	}
	return session, nil
}
