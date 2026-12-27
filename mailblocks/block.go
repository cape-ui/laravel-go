package mailblocks

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

type Block interface {
	HTML() string
}

type compactBlock interface {
	compactHTML() string
}

type Variant string

const (
	Neutral Variant = "neutral"
	Info    Variant = "info"
	Success Variant = "success"
	Warning Variant = "warning"
	Danger  Variant = "danger"
)

func (v Variant) template(name string) string {
	switch v {
	case Info, Success, Warning, Danger:
		return name + "-" + string(v)
	default:
		return name + "-" + string(Neutral)
	}
}

func slot(value any) mustache.View {
	switch value := value.(type) {
	case nil:
		return nil
	case template.HTML:
		return ready(string(value))
	case Block:
		return ready(value.HTML())
	default:
		return mustache.View{"text": fmt.Sprint(value), "html": ""}
	}
}

func ready(html string) mustache.View {
	return mustache.View{"text": "", "html": html}
}

func drawn(part any, compact bool) string {
	switch part := part.(type) {
	case nil:
		return ""
	case template.HTML:
		return string(part)
	case Block:
		if smaller, ok := part.(compactBlock); ok && compact {
			return smaller.compactHTML()
		}

		return part.HTML()
	default:
		text := fmt.Sprint(part)
		if text == "" {
			return ""
		}

		return drawn(Text{Text: text}, compact)
	}
}

func stack(parts []any, compact bool) mustache.View {
	var rows []mustache.View
	for _, part := range parts {
		if html := drawn(part, compact); html != "" {
			rows = append(rows, mustache.View{"html": html, "first": len(rows) == 0})
		}
	}

	return mustache.View{"rows": rows, "filled": len(rows) > 0}
}

func framed(first any, content []any, last any) []any {
	parts := append([]any{first}, content...)

	return append(parts, last)
}

func quantity(count any) (sign any, number string) {
	number = fmt.Sprint(count)
	if rest, ok := strings.CutPrefix(number, "×"); ok {
		return "×", rest
	}

	return nil, number
}
