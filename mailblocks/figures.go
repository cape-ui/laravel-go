package mailblocks

import (
	"html/template"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

type StatTile struct {
	Value   any
	Label   any
	Note    any
	Variant Variant
	Image   *Image
}

func (s StatTile) HTML() string {
	figure := template.HTML(render(s.Variant.template("stat-figure"), mustache.View{
		"value": s.Value,
		"label": slot(s.Label),
		"note":  slot(s.Note),
	}))
	if s.Image == nil {
		return render("stat-tile", stack([]any{figure}, false))
	}

	return render("stat-tile", stack([]any{figure, *s.Image}, false))
}

type StatList []StatRow

type StatRow struct {
	Value   any
	Label   any
	Note    any
	Variant Variant
}

func (s StatList) HTML() string {
	if len(s) == 0 {
		return ""
	}

	rows := make([]mustache.View, len(s))
	for index, row := range s {
		rows[index] = mustache.View{"html": render(row.Variant.template("stat-row"), mustache.View{
			"value": row.Value,
			"label": slot(row.Label),
			"note":  slot(row.Note),
			"first": index == 0,
		})}
	}

	return render("stat-list", mustache.View{"rows": rows})
}

type CompactList []ListRow

type ListRow struct {
	Count  any
	Name   any
	Detail any
}

func (c CompactList) HTML() string {
	return c.drawn("compact-list", func(row ListRow, view mustache.View) {
		view["count"] = row.Count
	})
}

func (c CompactList) compactHTML() string {
	return c.drawn("compact-list-compact", func(row ListRow, view mustache.View) {
		view["sign"], view["count"] = quantity(row.Count)
	})
}

func (c CompactList) drawn(name string, count func(row ListRow, view mustache.View)) string {
	if len(c) == 0 {
		return ""
	}

	rows := make([]mustache.View, len(c))
	for index, row := range c {
		rows[index] = mustache.View{"name": slot(row.Name), "detail": slot(row.Detail)}
		count(row, rows[index])
	}

	return render(name, mustache.View{"rows": rows})
}
