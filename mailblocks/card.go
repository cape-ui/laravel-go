package mailblocks

import (
	"html/template"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

type Card struct {
	Title   any
	Badge   *Badge
	Content []any
	Footer  any
}

func (c Card) HTML() string {
	return render("card", stack(framed(c.title(), c.Content, c.footer()), false))
}

func (c Card) title() any {
	if c.Title == nil && c.Badge == nil {
		return nil
	}

	view := mustache.View{"title": slot(c.Title)}
	if c.Badge != nil {
		view["badge"] = slot(*c.Badge)
	}

	return template.HTML(render("card-title", view))
}

func (c Card) footer() any {
	if c.Footer == nil {
		return nil
	}

	return template.HTML(render("card-footer", mustache.View{"footer": slot(c.Footer)}))
}

type Badge struct {
	Label   any
	Variant Variant
}

func (b Badge) HTML() string {
	return render(b.Variant.template("badge"), mustache.View{"label": slot(b.Label)})
}

func (b Badge) compactHTML() string {
	return render(b.Variant.template("badge-compact"), mustache.View{"label": slot(b.Label)})
}

type CodeBlock []string

func (c CodeBlock) HTML() string {
	return c.drawn("code-block")
}

func (c CodeBlock) compactHTML() string {
	return c.drawn("code-block-compact")
}

func (c CodeBlock) drawn(name string) string {
	if len(c) == 0 {
		return ""
	}

	return render(name, mustache.View{"firstLine": c[0], "furtherLines": []string(c[1:])})
}
