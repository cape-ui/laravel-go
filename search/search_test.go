package search_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/cape-ui/laravel-go/heroicons"
	"github.com/cape-ui/laravel-go/internal/testapp"
	"github.com/cape-ui/laravel-go/search"
)

var titles = []string{"Orders", "Order returns", "Invoices", "Offers", "Ordering rules", "Orbit", "Ore", "Oregano"}

var pages = search.Source{
	Key:   "pages",
	Label: "Pages",
	Tips:  []search.Tip{{Example: "orders", Description: "Finds the orders page"}},
	Search: func(_ context.Context, query string, limit int) ([]search.Hit, error) {
		var hits []search.Hit
		for _, title := range titles {
			if strings.Contains(strings.ToLower(title), strings.ToLower(query)) && len(hits) < limit {
				hits = append(hits, search.Hit{Title: title, URL: "/" + strings.ToLower(title), Icon: "o-document"})
			}
		}

		return hits, nil
	},
}

func viewUsers() auth.Ability[testapp.User] {
	return func(_ context.Context, user *testapp.User) error { return auth.Allow(user.IsAdmin) }
}

var users = search.Source{
	Key:     "users",
	Label:   "Users",
	Visible: viewUsers().Allowed,
	Leads:   func(query string) bool { return strings.HasPrefix(query, "ore") },
	Tips:    []search.Tip{{Example: "alice@example.com", Description: "Finds a user by email"}},
	Search: search.Models(func(user testapp.User) search.Hit {
		return search.Hit{Title: user.Name, URL: "/users/" + strconv.FormatInt(user.ID, 10), Subtitle: user.Email, Icon: "o-user"}
	}),
}

type memory struct{ hits []search.Hit }

func (m *memory) Recent(_ context.Context, limit int) ([]search.Hit, error) {
	return m.hits[:min(len(m.hits), limit)], nil
}

func (m *memory) Remember(_ context.Context, hit search.Hit, limit int) error {
	m.hits = slices.DeleteFunc(m.hits, func(known search.Hit) bool { return known.URL == hit.URL })
	m.hits = slices.Insert(m.hits, 0, hit)
	m.hits = m.hits[:min(len(m.hits), limit)]

	return nil
}

func newApp(t *testing.T, endpoint search.Endpoint, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	endpoint.Icons = heroicons.Set
	if endpoint.Sources == nil {
		endpoint.Sources = []search.Source{pages, users}
	}

	return testapp.New(t, func(route *routing.Router) {
		route.Get("/search", endpoint.Search)
		route.Post("/search/recent", endpoint.Remember)
	}, with...)
}

func admin(user *testapp.User) { user.IsAdmin = true }

func groupKeys(t *testing.T, client *laraveltest.Client, query string) []string {
	t.Helper()

	var keys []string
	client.GetJSON("/search?q="+query).AssertOK().AssertJSONPathWhere("data.groups", func(groups []struct {
		Key string `json:"key"`
	}) bool {
		for _, group := range groups {
			keys = append(keys, group.Key)
		}

		return true
	})

	return keys
}

func TestGuestsAreRejected(t *testing.T) {
	newApp(t, search.Endpoint{}).GetJSON("/search?q=orders").AssertUnauthorized()
}

func TestAnEmptyQueryAnswersWithTheTipsOfTheVisibleSources(t *testing.T) {
	client := newApp(t, search.Endpoint{})

	client.ActingAs(testapp.Member(t, client)).GetJSON("/search?q=").AssertOK().AssertExactJSON(map[string]any{"data": map[string]any{
		"query":  "",
		"groups": []any{},
		"recent": []any{},
		"icons":  map[string]any{},
		"tips":   []any{map[string]any{"example": "orders", "description": "Finds the orders page"}},
	}})
	client.ActingAs(testapp.Member(t, client, admin)).GetJSON("/search").
		AssertJSONPath("data.tips.0.example", "orders").
		AssertJSONPath("data.tips.1.example", "alice@example.com")
}

func TestAQueryAnswersWithGroupsAndTheirIcons(t *testing.T) {
	client := newApp(t, search.Endpoint{})

	client.ActingAs(testapp.Member(t, client)).GetJSON("/search?q=+order+").
		AssertOK().
		AssertJSONPath("data.query", "order").
		AssertJSONCount("data.groups", 1).
		AssertJSONPath("data.groups.0.key", "pages").
		AssertJSONPath("data.groups.0.label", "Pages").
		AssertJSONPath("data.groups.0.hits.0", map[string]any{
			"title": "Orders", "url": "/orders", "subtitle": nil, "icon": "o-document", "kind": nil, "data": map[string]any{},
		}).
		AssertJSONPath("data.icons.o-document.box", "0 0 24 24").
		AssertJSONPath("data.icons.o-document.stroke", true).
		AssertJSONCount("data.tips", 0)
}

func TestTheLimitsOfTheEndpointAreKept(t *testing.T) {
	client := newApp(t, search.Endpoint{LimitPerSource: 2, MaxQueryLength: 5})
	member := client.ActingAs(testapp.Member(t, client))

	member.GetJSON("/search?q=o").AssertJSONCount("data.groups.0.hits", 2)
	member.GetJSON("/search?q=order").AssertOK()
	member.GetJSON("/search?q=orders").AssertInvalid("q")

	standard := newApp(t, search.Endpoint{})
	member = standard.ActingAs(testapp.Member(t, standard))
	member.GetJSON("/search?q=o").AssertJSONCount("data.groups.0.hits", 6)
	member.GetJSON("/search?q=" + strings.Repeat("x", 101)).AssertInvalid("q")
}

func TestSourcesHiddenFromTheUserAreNeverAsked(t *testing.T) {
	hidden := search.Source{
		Key:     "secrets",
		Visible: viewUsers().Allowed,
		Search: func(context.Context, string, int) ([]search.Hit, error) {
			return nil, errors.New("asked although hidden")
		},
	}
	client := newApp(t, search.Endpoint{Sources: []search.Source{hidden, pages}})

	if keys := groupKeys(t, client.ActingAs(testapp.Member(t, client)), "order"); !slices.Equal(keys, []string{"pages"}) {
		t.Fatalf("got %v", keys)
	}
	client.ActingAs(testapp.Member(t, client, admin)).GetJSON("/search?q=order").AssertInternalServerError()
}

func TestModelsBecomeHits(t *testing.T) {
	client := newApp(t, search.Endpoint{})
	alice := testapp.Member(t, client, func(user *testapp.User) { user.Name, user.Email = "Alice Example", "alice@example.com" })

	client.ActingAs(testapp.Member(t, client, admin)).GetJSON("/search?q=alice").
		AssertJSONPath("data.groups.0.key", "users").
		AssertJSONCount("data.groups.0.hits", 1).
		AssertJSONPath("data.groups.0.hits.0", map[string]any{
			"title": "Alice Example", "url": "/users/" + strconv.FormatInt(alice.ID, 10), "subtitle": "alice@example.com", "icon": "o-user", "kind": nil, "data": map[string]any{},
		})
}

func TestASourceThatLeadsForTheQueryComesFirst(t *testing.T) {
	client := newApp(t, search.Endpoint{})
	testapp.Member(t, client, func(user *testapp.User) { user.Name = "Ore Admin" })
	member := client.ActingAs(testapp.Member(t, client, admin))

	if keys := groupKeys(t, member, "ore"); !slices.Equal(keys, []string{"users", "pages"}) {
		t.Errorf("got %v", keys)
	}
	if keys := groupKeys(t, member, "or"); !slices.Equal(keys, []string{"pages", "users"}) {
		t.Errorf("got %v", keys)
	}
}

func TestLabelsAndTipsAreTranslated(t *testing.T) {
	german := fstest.MapFS{"de.json": {Data: []byte(`{"Pages": "Seiten", "Finds the orders page": "Findet die Bestellungen"}`)}}
	client := newApp(t, search.Endpoint{}, laraveltest.Env(map[string]string{"APP_LOCALE": "de"}),
		laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) { options.Translations = german }))
	member := client.ActingAs(testapp.Member(t, client))

	member.GetJSON("/search?q=order").AssertJSONPath("data.groups.0.label", "Seiten")
	member.GetJSON("/search").AssertJSONPath("data.tips.0.description", "Findet die Bestellungen")
}

func TestOpenedHitsComeBackNewestFirstAndOnlyOnce(t *testing.T) {
	client := newApp(t, search.Endpoint{Recent: &memory{}, RecentLimit: 2})
	member := client.ActingAs(testapp.Member(t, client))

	member.PostJSON("/search/recent", map[string]any{"title": "Orders", "url": "/orders", "icon": "o-document", "data": []any{}}).AssertNoContent()
	member.PostJSON("/search/recent", map[string]any{"title": "SP1001", "url": "/orders/1", "kind": "order", "data": map[string]any{"customer": "Acme"}}).AssertNoContent()
	member.GetJSON("/search?q=").
		AssertJSONPath("data.recent.0.title", "SP1001").
		AssertJSONPath("data.recent.0.data", map[string]any{"customer": "Acme"}).
		AssertJSONPath("data.recent.1.title", "Orders").
		AssertJSONPath("data.icons.o-document.box", "0 0 24 24")

	member.PostJSON("/search/recent", map[string]any{"title": "Orders", "url": "/orders"}).AssertNoContent()
	member.PostJSON("/search/recent", map[string]any{"title": "Invoices", "url": "http://example.com/invoices"}).AssertNoContent()
	member.GetJSON("/search").
		AssertJSONCount("data.recent", 2).
		AssertJSONPath("data.recent.0.title", "Invoices").
		AssertJSONPath("data.recent.1.title", "Orders")
	member.GetJSON("/search?q=ord").AssertJSONCount("data.recent", 0)
}

func TestALinkLeadingOffTheSiteIsRefused(t *testing.T) {
	store := &memory{}
	client := newApp(t, search.Endpoint{Recent: store})
	member := client.ActingAs(testapp.Member(t, client))

	for _, link := range []string{
		"https://evil.example/login", "//evil.example/login", `/\evil.example/login`, "/\t/evil.example", "javascript:alert(1)",
		"https://example.com@evil.example/", "orders", "ftp://example.com/orders",
	} {
		member.PostJSON("/search/recent", map[string]any{"title": "Elsewhere", "url": link}).AssertInvalid("url")
	}
	if len(store.hits) > 0 {
		t.Fatalf("remembered %v", store.hits)
	}
}

func TestTheComponentGetsItsProps(t *testing.T) {
	client := newApp(t, search.Endpoint{})
	user := testapp.Member(t, client)

	for want, props := range map[string]search.Props{
		`{"searchUrl":"/search","recentUrl":null,"recentKey":"cape-search:recent","recentLimit":8}`:                                           search.Endpoint{}.Props(client.Context(), "/search", ""),
		`{"searchUrl":"/search","recentUrl":"/search/recent","recentKey":"cape-search:recent:` + user.AuthIdentifier() + `","recentLimit":3}`: search.Endpoint{RecentLimit: 3}.Props(client.ActingAs(user).Context(), "/search", "/search/recent"),
	} {
		if got, err := json.Marshal(props); err != nil || string(got) != want {
			t.Errorf("got %s (%v), want %s", got, err, want)
		}
	}
}

func TestAHitStoredByPHPIsReadBack(t *testing.T) {
	var hit search.Hit
	stored := `{"title":"Orders","url":"/orders","subtitle":null,"icon":"o-document","kind":null,"data":[]}`
	if err := json.Unmarshal([]byte(stored), &hit); err != nil {
		t.Fatal(err)
	}
	if hit.Title != "Orders" || hit.Icon != "o-document" || hit.Subtitle != "" || len(hit.Data) != 0 {
		t.Fatalf("got %+v", hit)
	}
}
