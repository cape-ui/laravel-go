package datagrid

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/pagination"
)

const DefaultPerPage = 50

func PerPageOptions() []int {
	return []int{5, 10, 30, 50, 100, 200}
}

func PerPage(size int) int {
	if slices.Contains(PerPageOptions(), size) {
		return size
	}

	return DefaultPerPage
}

type Listing struct {
	Sortable       []string
	Sort           string
	Descending     bool
	PerPage        []int
	DefaultPerPage int
}

type State struct {
	Q       string
	Sort    string
	Dir     string
	Page    int
	PerPage int
}

func (l Listing) State(query url.Values) State {
	state := State{
		Q:       strings.TrimSpace(query.Get("q")),
		Sort:    query.Get("sort"),
		Dir:     query.Get("dir"),
		Page:    max(1, numberIn(query, "page")),
		PerPage: numberIn(query, "perPage"),
	}

	if !slices.Contains(l.Sortable, state.Sort) {
		state.Sort = l.Sort
	}
	if state.Dir != "asc" && state.Dir != "desc" {
		state.Dir = "asc"
		if l.Descending {
			state.Dir = "desc"
		}
	}

	sizes := l.PerPage
	if len(sizes) == 0 {
		sizes = PerPageOptions()
	}
	if !slices.Contains(sizes, state.PerPage) {
		state.PerPage = cmp.Or(l.DefaultPerPage, DefaultPerPage)
		if l.DefaultPerPage == 0 && !slices.Contains(sizes, DefaultPerPage) {
			state.PerPage = sizes[0]
		}
	}

	return state
}

func (s State) Direction() db.Direction {
	if s.Dir == "desc" {
		return db.Desc
	}

	return db.Asc
}

func numberIn(query url.Values, key string) int {
	number, _ := strconv.Atoi(query.Get(key))

	return number
}

type Rows[R any] struct {
	Rows []R  `json:"rows"`
	Meta Meta `json:"meta"`
}

type Meta struct {
	Paginated bool `json:"paginated"`
	Total     int  `json:"total"`
	Page      int  `json:"page"`
	PerPage   int  `json:"perPage"`
	LastPage  int  `json:"lastPage"`
	From      *int `json:"from"`
	To        *int `json:"to"`
}

type Fetch[T any] func(ctx context.Context, page pagination.Page) (*pagination.Paginator[T], error)

func Paginate[T, R any](ctx context.Context, fetch Fetch[T], state State, present func(items []T) ([]R, error)) (Rows[R], error) {
	page, err := fetch(ctx, pagination.Page{Number: state.Page, Size: state.PerPage})
	if err == nil && len(page.Items()) == 0 && state.Page > 1 {
		page, err = fetch(ctx, pagination.Page{Number: page.LastPage(), Size: state.PerPage})
	}
	if err != nil {
		return Rows[R]{}, err
	}

	rows, err := present(page.Items())
	if err != nil {
		return Rows[R]{}, err
	}
	if rows == nil {
		rows = []R{}
	}

	meta := Meta{
		Paginated: true,
		Total:     page.Total(),
		Page:      page.CurrentPage(),
		PerPage:   page.PerPage(),
		LastPage:  page.LastPage(),
	}
	if count := len(page.Items()); count > 0 {
		first := (meta.Page-1)*meta.PerPage + 1
		meta.From, meta.To = new(first), new(first+count-1)
	}

	return Rows[R]{Rows: rows, Meta: meta}, nil
}

func Each[T, R any](present func(item T) R) func(items []T) ([]R, error) {
	return func(items []T) ([]R, error) {
		rows := make([]R, 0, len(items))
		for _, item := range items {
			rows = append(rows, present(item))
		}

		return rows, nil
	}
}

func All[R any](rows []R) Rows[R] {
	if rows == nil {
		rows = []R{}
	}

	meta := Meta{Total: len(rows), Page: 1, PerPage: len(rows), LastPage: 1}
	if len(rows) > 0 {
		meta.From, meta.To = new(1), new(len(rows))
	}

	return Rows[R]{Rows: rows, Meta: meta}
}
