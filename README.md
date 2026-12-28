<p align="center">
  <a href="https://github.com/cape-ui/laravel-go">
    <img src="https://raw.githubusercontent.com/cape-ui/laravel-go/main/docs/logo.svg" alt="Cape UI for Laravel Go Logo" width="200">
  </a>
</p>

<h1 align="center">Cape UI for Laravel Go</h1>

<p align="center">
The <a href="https://go.laravel.com">Laravel for Go</a> backend for <a href="https://github.com/cape-ui/cape-ui">Cape UI</a>. Ready-made endpoints for the datagrid, the search and the file manager, and building blocks for mails, the counterpart of <a href="https://github.com/cape-ui/laravel-php">cape-ui/laravel-php</a>.
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/cape-ui/laravel-go"><img src="https://img.shields.io/github/v/tag/cape-ui/laravel-go?label=version&style=flat-square" alt="Version"></a>
  <a href="https://github.com/cape-ui/laravel-go/actions/workflows/tests.yml"><img src="https://img.shields.io/github/actions/workflow/status/cape-ui/laravel-go/tests.yml?branch=main&label=tests&style=flat-square" alt="GitHub Actions"></a>
  <a href="https://github.com/cape-ui/laravel-go/blob/main/LICENSE.md"><img src="https://img.shields.io/github/license/cape-ui/laravel-go.svg?style=flat-square" alt="License"></a>
</p>

---

Cape components describe the endpoints they need themselves. This package is one implementation of those contracts, not a requirement: an application may answer them with its own code instead, for one feature or for all of them.

## Highlights

- **Datagrid** — rows with sorting and pagination, saved views and preferences per user
- **Search** — one endpoint over any number of sources, each deciding who may see it, with support for `go.laravel.com/search`
- **File manager** — drives, folders, uploads, previews, comments, trash and search inside files, with access rights per drive
- **Mail** — HTML mails in the look of Cape, put together from Go values
- **Nothing happens on its own** — no routes, pages or migrations are registered; the application chooses the address, the middleware and the access rules
- **Works with existing data** — reads the saved views and preferences written by `cape-ui/laravel-php`
- **Works with any frontend setup** — Laravel Islands, Inertia or a separate frontend talking to an API

## Installation

```shell
go get github.com/cape-ui/laravel-go
npm install @cape-ui/cape-ui
```

Laravel for Go 0.7 and Go 1.27 or later are required. Datagrid, search and mail are values you use directly. Only the file manager is registered with the application, since it brings a job and commands.

## A Quick Look

A source says what the global search finds and who may see it:

```go
var Search = search.Endpoint{
	Sources: []search.Source{{
		Key:     "orders",
		Label:   "Orders",
		Visible: policies.ViewOrders().Allowed,
		Search: func(ctx context.Context, query string, limit int) ([]search.Hit, error) {
			orders, err := model.Query[models.Order]().WhereLike("number", query+"%", false).Limit(limit).Get(ctx)
			if err != nil {
				return nil, err
			}

			var hits []search.Hit
			for _, order := range orders {
				hits = append(hits, search.Hit{Title: order.Number, URL: "/orders/" + order.Number, Icon: "o-document"})
			}

			return hits, nil
		},
	}},
	Icons: heroicons.Set,
}
```

```go
signedIn := route.Middleware(auth.Authenticate{})
signedIn.Get("/search", handlers.Search.Search).Name("search")
```

## Documentation

- **[Requests from the browser](docs/requests.md)** — the request client and the CSRF token
- **[Datagrid](docs/datagrid.md)** — rows, saved views and preferences
- **[Search](docs/search.md)** — sources, remembered hits and icons
- **[File manager](docs/file-manager.md)** — drives, access, uploads and upkeep
- **[Mail](docs/mail.md)** — building blocks for HTML mails
- **[Differences from laravel-php](docs/differences.md)** — for applications moving from PHP

The components themselves: **[cape-ui.github.io/cape-ui](https://cape-ui.github.io/cape-ui/)**

## Testing

```shell
go test ./...
```

The tests run on SQLite in memory. Set `DATABASE_URL` to run them on another database:

```shell
DATABASE_URL=mariadb://root:secret@127.0.0.1/cape go test ./...
```

## License

[MIT](LICENSE.md). The icons in `heroicons` are [Heroicons](https://heroicons.com) by Tailwind Labs, under their own [MIT license](heroicons/LICENSE).
