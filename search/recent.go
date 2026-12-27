package search

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

type RecentHits interface {
	Recent(ctx context.Context, limit int) ([]Hit, error)
	Remember(ctx context.Context, hit Hit, limit int) error
}

type recentInput struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Subtitle string `json:"subtitle"`
	Icon     string `json:"icon"`
	Kind     string `json:"kind"`
	Data     any    `json:"data"`
}

func (i *recentInput) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Title, rule.Required, rule.Max(255)),
		rule.Field(&i.URL, rule.Required, rule.Max(2000)),
		rule.Field(&i.Subtitle, rule.Max(255)),
		rule.Field(&i.Icon, rule.Max(100)),
		rule.Field(&i.Kind, rule.Max(60)),
	)
}

func (e Endpoint) Remember(r *web.Request) *web.Response {
	if e.Recent == nil {
		return web.Fail(errors.New("cape: the search endpoint remembers no hits without a Recent store"))
	}
	if err := auth.Authenticated(r); err != nil {
		return web.Fail(err)
	}
	given, err := r.Validate[recentInput]()
	if err != nil {
		return web.Fail(err)
	}
	if !isInternal(given.URL, r.Hostname()) {
		return web.Fail(invalid.Field(r, "url", "The link must point inside this application."))
	}

	data, _ := given.Data.(map[string]any)
	hit := Hit{
		Title:    given.Title,
		URL:      given.URL,
		Subtitle: given.Subtitle,
		Icon:     given.Icon,
		Kind:     given.Kind,
		Data:     data,
	}
	if err := e.Recent.Remember(r, hit, e.recentLimit()); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func (e Endpoint) recent(ctx context.Context) ([]Hit, error) {
	if e.Recent == nil || !auth.Check(ctx) {
		return []Hit{}, nil
	}

	hits, err := e.Recent.Recent(ctx, e.recentLimit())
	if hits == nil {
		hits = []Hit{}
	}

	return hits, err
}

func (e Endpoint) recentLimit() int {
	return cmp.Or(e.RecentLimit, defaultRecentLimit)
}

// Browsers read a backslash as a slash and skip control characters, so "/\host" would leave the site.
func isInternal(link, host string) bool {
	if strings.Contains(link, `\`) || strings.ContainsFunc(link, unicode.IsControl) {
		return false
	}
	if strings.HasPrefix(link, "/") {
		return !strings.HasPrefix(link, "//")
	}

	target, err := url.Parse(link)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
		return false
	}

	return strings.EqualFold(target.Hostname(), host)
}
