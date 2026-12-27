package mailblocks

import (
	"cmp"
	"html/template"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

type Document struct {
	Title     string
	Preheader string
	Content   []any
	Footer    any
	Lang      string
	Compact   bool
}

func (d Document) HTML() string {
	view := stack(framed(nil, d.Content, d.footer()), d.Compact)
	view["title"] = d.Title
	view["lang"] = cmp.Or(d.Lang, "en")
	view["compact"] = d.Compact
	if d.Preheader != "" {
		view["preheader"] = mustache.View{"text": d.Preheader}
	}

	return render("document", view)
}

func (d Document) footer() any {
	if d.Footer == nil || d.Footer == "" {
		return nil
	}

	name := "document-footer"
	if d.Compact {
		name = "document-footer-compact"
	}

	return template.HTML(render(name, mustache.View{"footer": slot(d.Footer)}))
}

type Header struct {
	Title    any
	Subtitle any
}

func (h Header) HTML() string {
	return render("header", h.view())
}

func (h Header) compactHTML() string {
	return render("header-compact", h.view())
}

func (h Header) view() mustache.View {
	return mustache.View{"title": slot(h.Title), "subtitle": slot(h.Subtitle)}
}

type Heading struct {
	Text any
}

func (h Heading) HTML() string {
	return render("heading", mustache.View{"text": slot(h.Text)})
}

type Text struct {
	Text any
}

func (t Text) HTML() string {
	return render("text", mustache.View{"text": slot(t.Text)})
}

func (t Text) compactHTML() string {
	return render("text-compact", mustache.View{"text": slot(t.Text)})
}

type Columns struct {
	Left  any
	Right any
}

func (c Columns) HTML() string {
	return render("columns", mustache.View{"left": drawn(c.Left, false), "right": drawn(c.Right, false)})
}

type Image struct {
	Src   string
	Alt   string
	Width int
}

func (i Image) HTML() string {
	return render("image", mustache.View{"src": i.Src, "alt": i.Alt, "width": i.Width})
}
