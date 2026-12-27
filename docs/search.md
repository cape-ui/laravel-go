# Search

One endpoint answers the `GlobalSearch` component, in the shape the
[search contract](https://github.com/cape-ui/cape-ui/blob/main/docs/contracts/search.md) names.

```go
var Search = search.Endpoint{
	Sources: []search.Source{orders, customers},
	Recent:  RecentHits{},
	Icons:   heroicons.Set,
}
```

```go
signedIn := route.Middleware(auth.Authenticate{})
signedIn.Get("/search", handlers.Search.Search).Name("search")
signedIn.Post("/search/recent", handlers.Search.Remember).Name("search.recent")
```

| Field of `Endpoint` | Meaning | Default |
| --- | --- | --- |
| `Sources` | what is searched, in the order shown | |
| `Recent` | store for opened hits | kept in the browser |
| `Icons` | drawings sent along with the hits | none |
| `LimitPerSource` | hits per source | 6 |
| `MaxQueryLength` | longest query, in characters | 100 |
| `RecentLimit` | remembered hits per person | 8 |

## Sources

A source says what it finds and who may see it:

```go
var orders = search.Source{
	Key:     "orders",
	Label:   "Orders",
	Visible: policies.ViewOrders().Allowed,
	Search: func(ctx context.Context, query string, limit int) ([]search.Hit, error) {
		found, err := model.Query[models.Order]().WhereLike("number", query+"%", false).Limit(limit).Get(ctx)
		if err != nil {
			return nil, err
		}

		var hits []search.Hit
		for _, order := range found {
			hits = append(hits, search.Hit{Title: order.Number, URL: "/orders/" + order.Number, Icon: "o-document"})
		}

		return hits, nil
	},
}
```

- `Visible` is any `func(ctx context.Context) (bool, error)`; the `Allowed` method of an ability
  fits. Without it, every signed-in person sees the source. A hidden source is never searched.
- `Leads` moves the source to the front for queries it recognises, such as an order number.
- `Tips` adds examples to the empty state: `[]search.Tip{{Example: "SP1001", Description: "Finds an order"}}`.
- Labels and tip descriptions are translated with the application's language files.

For models searchable with `go.laravel.com/search`, `Models` does the searching:

```go
var customers = search.Source{
	Key:   "customers",
	Label: "Customers",
	Search: search.Models(func(customer models.Customer) search.Hit {
		return search.Hit{Title: customer.Name, URL: "/customers/" + customer.Slug, Subtitle: customer.City, Icon: "o-user"}
	}),
}
```

Further arguments narrow the search: `func(b *engine.Builder[models.Customer]) *engine.Builder[models.Customer]`,
where `engine` is `go.laravel.com/search`.

## Remembered hits

To keep opened hits on the server, implement `search.RecentHits` and set it as `Recent`:

```go
type RecentHits interface {
	Recent(ctx context.Context, limit int) ([]Hit, error)
	Remember(ctx context.Context, hit Hit, limit int) error
}
```

Both are asked for the person signed in on `ctx`. A `Hit` is stored and read as JSON. Links
that lead off the site are refused before they reach the store.

## Props of the component

```go
handlers.Search.Props(r, "/search", "/search/recent")
```

Leave the second address empty when opened hits stay in the browser.

## Icons

Hits name their icons. With `Icons: heroicons.Set` the answer carries the drawing of every
Heroicon a hit names: `o-document` (outline), `s-` (solid), `m-` (mini) and `c-` (micro).
Without it the frontend registers the icons it uses, and the binary stays free of the set.
