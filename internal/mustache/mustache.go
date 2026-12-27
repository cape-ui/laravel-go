package mustache

import (
	"fmt"
	"strings"
)

type View = map[string]any

type Template []node

type node struct {
	kind     kind
	text     string
	children []node
}

type kind int

const (
	literal kind = iota
	escaped
	raw
	section
	inverted
)

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;")

func Parse(source string) (Template, error) {
	nodes, rest, err := parse(source, "")
	if err == nil && rest != "" {
		err = fmt.Errorf("mustache: %q follows the end of the template", rest)
	}

	return nodes, err
}

func (t Template) Render(view View) string {
	var out strings.Builder
	render(&out, t, []any{view})

	return out.String()
}

func parse(source, open string) (nodes []node, rest string, err error) {
	for {
		before, tag, found := strings.Cut(source, "{{")
		if before != "" {
			nodes = append(nodes, node{kind: literal, text: before})
		}
		if !found {
			if open != "" {
				return nil, "", fmt.Errorf("mustache: section %q is never closed", open)
			}

			return nodes, "", nil
		}

		end := "}}"
		if strings.HasPrefix(tag, "{") {
			end = "}}}"
		}
		name, after, closed := strings.Cut(tag, end)
		if !closed || name == "" {
			return nil, "", fmt.Errorf("mustache: a tag is never closed")
		}
		source = after

		switch name[0] {
		case '{':
			nodes = append(nodes, node{kind: raw, text: name[1:]})
		case '#', '^':
			inner := node{kind: section, text: name[1:]}
			if name[0] == '^' {
				inner.kind = inverted
			}
			if inner.children, source, err = parse(source, inner.text); err != nil {
				return nil, "", err
			}
			nodes = append(nodes, inner)
		case '/':
			if name[1:] != open {
				return nil, "", fmt.Errorf("mustache: section %q is closed by %q", open, name[1:])
			}

			return nodes, source, nil
		default:
			nodes = append(nodes, node{kind: escaped, text: name})
		}
	}
}

func render(out *strings.Builder, nodes []node, stack []any) {
	for _, node := range nodes {
		switch node.kind {
		case literal:
			out.WriteString(node.text)
		case escaped:
			out.WriteString(escaper.Replace(strings.ToValidUTF8(textOf(lookup(stack, node.text)), "\uFFFD")))
		case raw:
			out.WriteString(textOf(lookup(stack, node.text)))
		case section:
			for _, item := range itemsOf(lookup(stack, node.text)) {
				render(out, node.children, append(stack[:len(stack):len(stack)], item))
			}
		case inverted:
			if len(itemsOf(lookup(stack, node.text))) == 0 {
				render(out, node.children, stack)
			}
		}
	}
}

func lookup(stack []any, name string) any {
	if name == "." {
		return stack[len(stack)-1]
	}
	for depth := len(stack) - 1; depth >= 0; depth-- {
		if view, ok := stack[depth].(View); ok {
			if value, known := view[name]; known {
				return value
			}
		}
	}

	return nil
}

func itemsOf(value any) []any {
	switch value := value.(type) {
	case nil:
		return nil
	case bool:
		if !value {
			return nil
		}
	case string:
		if value == "" {
			return nil
		}
	case View:
		if value == nil {
			return nil
		}
	case []View:
		return anyOf(value)
	case []string:
		return anyOf(value)
	}

	return []any{value}
}

func anyOf[T any](values []T) []any {
	items := make([]any, len(values))
	for index, value := range values {
		items[index] = value
	}

	return items
}

func textOf(value any) string {
	if value == nil {
		return ""
	}

	return fmt.Sprint(value)
}
