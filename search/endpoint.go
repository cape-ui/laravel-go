package search

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/lang"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/heroicons"
)

const (
	defaultLimitPerSource = 6
	defaultMaxQueryLength = 100
	defaultRecentLimit    = 8
)

type Endpoint struct {
	Sources        []Source
	Recent         RecentHits
	Icons          func(names []string) map[string]heroicons.Icon
	LimitPerSource int
	MaxQueryLength int
	RecentLimit    int
}

type Props struct {
	SearchURL   string  `json:"searchUrl"`
	RecentURL   *string `json:"recentUrl"`
	RecentKey   string  `json:"recentKey"`
	RecentLimit int     `json:"recentLimit"`
}

type group struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Hits  []Hit  `json:"hits"`
}

type found struct {
	Query  string                    `json:"query"`
	Groups []group                   `json:"groups"`
	Recent []Hit                     `json:"recent"`
	Icons  map[string]heroicons.Icon `json:"icons"`
	Tips   []Tip                     `json:"tips"`
}

type searchInput struct {
	Q string `json:"q"`
}

func (e Endpoint) Props(ctx context.Context, searchURL, recentURL string) Props {
	key := "cape-search:recent"
	if id := auth.ID(ctx); id != "" {
		key += ":" + id
	}

	return Props{
		SearchURL:   searchURL,
		RecentURL:   nullable(recentURL),
		RecentKey:   key,
		RecentLimit: e.recentLimit(),
	}
}

func (e Endpoint) Search(r *web.Request) *web.Response {
	// Query binding would silently drop a query that is too long instead of refusing it.
	given := searchInput{Q: r.URL.Query().Get("q")}
	limit := cmp.Or(e.MaxQueryLength, defaultMaxQueryLength)
	refused, err := validation.Validate(r, &given, rule.Field(&given.Q, rule.Max(limit)))
	if err != nil {
		return web.Fail(err)
	}
	if len(refused) > 0 {
		return web.Fail(&web.InputError{Fields: refused})
	}

	sources, err := e.visibleSources(r)
	if err != nil {
		return web.Fail(err)
	}

	query := strings.TrimSpace(given.Q)
	answer := found{Query: query, Groups: []group{}, Recent: []Hit{}, Tips: []Tip{}}
	if query == "" {
		answer.Tips = tips(r, sources)
		answer.Recent, err = e.recent(r)
	} else {
		answer.Groups, err = e.groups(r, sources, query)
	}
	if err != nil {
		return web.Fail(err)
	}
	answer.Icons = e.icons(answer)

	return web.JSON(map[string]any{"data": answer})
}

func (e Endpoint) visibleSources(ctx context.Context) ([]Source, error) {
	if !auth.Check(ctx) {
		return nil, nil
	}

	var visible []Source
	for _, source := range e.Sources {
		may, err := source.visibleTo(ctx)
		if err != nil {
			return nil, err
		}
		if may {
			visible = append(visible, source)
		}
	}

	return visible, nil
}

func (e Endpoint) groups(ctx context.Context, sources []Source, query string) ([]group, error) {
	slices.SortStableFunc(sources, func(a, b Source) int {
		return a.rank(query) - b.rank(query)
	})

	groups := []group{}
	for _, source := range sources {
		hits, err := source.Search(ctx, query, cmp.Or(e.LimitPerSource, defaultLimitPerSource))
		if err != nil {
			return nil, err
		}
		if len(hits) > 0 {
			groups = append(groups, group{Key: source.Key, Label: lang.Get(ctx, source.Label), Hits: hits})
		}
	}

	return groups, nil
}

func (e Endpoint) icons(answer found) map[string]heroicons.Icon {
	hits := slices.Clone(answer.Recent)
	for _, group := range answer.Groups {
		hits = append(hits, group.Hits...)
	}

	var names []string
	for _, hit := range hits {
		if hit.Icon != "" {
			names = append(names, hit.Icon)
		}
	}
	if e.Icons == nil || len(names) == 0 {
		return map[string]heroicons.Icon{}
	}

	return e.Icons(names)
}

func tips(ctx context.Context, sources []Source) []Tip {
	collected := []Tip{}
	for _, source := range sources {
		for _, tip := range source.Tips {
			collected = append(collected, Tip{Example: tip.Example, Description: lang.Get(ctx, tip.Description)})
		}
	}

	return collected
}
