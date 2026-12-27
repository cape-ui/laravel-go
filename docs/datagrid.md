# Datagrid

The package answers in the shape the
[datagrid contract](https://github.com/cape-ui/cape-ui/blob/main/docs/contracts/datagrid.md)
names: rows with their pagination, saved views and preferences.

## Rows

A `Listing` says what the address of a table may ask for. Everything else falls back to the
defaults, so a parameter never reaches the query unchecked.

```go
var invoiceListing = datagrid.Listing{
	Sortable:   []string{"number", "customer", "total"},
	Sort:       "number",
	Descending: true,
}

func (InvoiceTable) Index(r *web.Request) *web.Response {
	state := invoiceListing.State(r.URL.Query())

	query := model.Query[models.Invoice]().OrderByDirection(state.Sort, state.Direction())
	if state.Q != "" {
		query = query.WhereLike("number", state.Q+"%", false)
	}

	rows, err := datagrid.Paginate(r, query.Paginate, state, datagrid.Each(newInvoiceRow))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(rows)
}
```

| Field of `Listing` | Meaning | Default |
| --- | --- | --- |
| `Sortable` | columns the address may sort by | none |
| `Sort`, `Descending` | order without a choice in the address | |
| `PerPage` | page sizes on offer | 5, 10, 30, 50, 100, 200 |
| `DefaultPerPage` | page size without a choice | 50, or the first on offer |

The last argument of `Paginate` turns the records of one page into rows. `Each` does it one
by one; a function of your own gets the whole page, to load what the rows share only once.
A page past the end answers with the last page. `datagrid.All(rows)` answers without pagination.

## Saved views

```go
var invoiceViews = datagrid.ViewProfiles{
	Section: "invoices",
	Fields: []datagrid.Field{
		datagrid.Text("q"),
		datagrid.OneOf("status", []string{"open", "paid"}),
		datagrid.Flag("overdue"),
	},
}
```

```go
signedIn := route.Middleware(auth.Authenticate{})
signedIn.Post("/invoices/views", invoiceViews.Store)
signedIn.Patch("/invoices/views/{profile}", invoiceViews.Update)
signedIn.Delete("/invoices/views/{profile}", invoiceViews.Destroy)
```

The route parameter has to be called `profile`. Only the owner may change or remove a view.

`Fields` says what a view may carry. A view travels to other people through a shared link, so
whatever is not declared, or does not fit, is dropped.

| Field | Keeps |
| --- | --- |
| `Text(key)`, `TextUpTo(key, length)` | trimmed text, cut at 100 or the given length |
| `ID(key)` | a whole number above zero |
| `Flag(key)` | `1` when on, nothing when off |
| `Tristate(key)` | `"1"` or `"0"`, nothing when not asked |
| `Date(key)` | a day such as `2026-12-27` |
| `OneOf(key, options)` | one of the options |
| `KeyList(key, options)` | the known keys of a comma-separated list |

A `Field` of your own is a key and a function: `datagrid.Field{Key: "range", Cast: castRange}`.

The page hands the table its starting state:

```go
views, err := invoiceViews.For(ctx, user.ID)              // the views of this person
opened, err := invoiceViews.Default(ctx, user.ID)         // the view to open on, or nil
shared, err := invoiceViews.Shared(ctx, ref, user.ID)     // a view opened by link, or nil
```

| Setting | Meaning | Default |
| --- | --- | --- |
| `Table` | table holding the views | `datatable_view_profiles` |
| `Limit` | views per person and section | 50 |
| `RefLength` | length of the reference in a link | 10 |
| `Authorize` | `func(r *web.Request) error`, asked before every change | signed in is enough |

## Preferences

```go
var invoicePreferences = datagrid.Preferences{
	Section: "invoices",
	Settings: []datagrid.Setting{
		datagrid.Columns("number", "customer", "total"),
		datagrid.Number("perPage", 10, 200, 50),
		datagrid.Toggle("dense", false),
	},
}
```

```go
signedIn.Put("/invoices/preferences", invoicePreferences.Update)
```

`invoicePreferences.For(ctx, user.ID)` returns every setting with the stored value or its
default. A value that does not fit is refused with `422`. `Choice(key, options, fallback)`
offers a fixed set of values. `Table` and `Authorize` work as they do for saved views; the
table is `datatable_preferences` by default.

## Tables

Tables made for `cape-ui/laravel-php` keep working as they are. A new application adds them in
a migration of its own:

```go
func CreateDatatableTables(ctx context.Context) error {
	err := schema.Create(ctx, "datatable_view_profiles", func(table *schema.Blueprint) {
		table.ID()
		table.String("public_ref").Length(10).Unique()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("section").Length(60)
		table.String("name").Length(60)
		table.JSON("payload")
		table.Boolean("is_default").Default(false)
		table.Timestamps()
		table.Index("user_id", "section")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "datatable_preferences", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("section").Length(60)
		table.String("key").Length(60)
		table.JSON("value").Nullable()
		table.Timestamps()
		table.Unique("user_id", "section", "key")
	})
}
```

Users need a numeric ID.
