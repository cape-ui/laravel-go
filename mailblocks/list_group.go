package mailblocks

import (
	"html/template"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

type ListGroup struct {
	Title   any
	Detail  any
	Note    any
	Content []any
}

func (g ListGroup) HTML() string {
	view := stack(g.Content, true)
	if view["filled"] == false {
		return ""
	}

	view["title"], view["detail"], view["note"] = slot(g.Title), slot(g.Detail), slot(g.Note)

	return render("list-group", view)
}

type ListEntry struct {
	Title   any
	Badge   *Badge
	Detail  any
	Count   any
	Content []any
}

func (e ListEntry) HTML() string {
	return render("list-entry", stack(framed(e.title(), e.Content, nil), true))
}

func (e ListEntry) title() any {
	view := mustache.View{"title": slot(e.Title), "detail": slot(e.Detail), "counted": e.Count != nil}
	if e.Badge != nil {
		view["badge"] = ready(e.Badge.compactHTML())
	}
	if e.Count != nil {
		view["sign"], view["count"] = quantity(e.Count)
	}

	return template.HTML(render("list-entry-title", view))
}
