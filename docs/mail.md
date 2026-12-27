# Mail

HTML mails in the look of Cape, from Go values: data in, HTML out, no view and no template of
your own.

What each block is for, the pictures and the limits of mail programs are described on
**[Mail](https://cape-ui.github.io/cape-ui/mail)** in the documentation of Cape. This page holds what is
particular to Go.

```go
import "github.com/cape-ui/laravel-go/mailblocks"

document := mailblocks.Document{
	Title:     "Import report",
	Preheader: "2 of 48 files failed",
	Content: []any{
		mailblocks.Header{Title: "Import report", Subtitle: "12 May, 07:00 to 13 May, 07:00"},
		mailblocks.Columns{
			Left: mailblocks.StatTile{Value: 48, Label: "Files", Note: "All suppliers"},
			Right: mailblocks.StatTile{
				Value: 2, Label: "Failed", Note: "Both from Northwind", Variant: mailblocks.Danger,
				Image: &mailblocks.Image{Src: "cid:failed-per-hour", Alt: "Failed files per hour", Width: 252},
			},
		},
		mailblocks.Heading{Text: "Failed"},
		mailblocks.Card{
			Title:   "prices.csv",
			Badge:   &mailblocks.Badge{Label: "3 attempts", Variant: mailblocks.Danger},
			Content: []any{`Column "price" is missing`, mailblocks.CodeBlock{"imports/prices.go:88", "jobs/import_file.go:41"}},
			Footer:  "Northwind · 03:00",
		},
	},
	Footer: "Sent every morning at 07:00.",
}

html := document.HTML()
```

## Blocks

| Block | Fields |
| --- | --- |
| `Document` | `Title`, `Preheader`, `Content`, `Footer`, `Lang` (`en` by default), `Compact` |
| `Header` | `Title`, `Subtitle` |
| `Heading`, `Text` | `Text` |
| `Columns` | `Left`, `Right` |
| `Image` | `Src`, `Alt`, `Width` |
| `Card` | `Title`, `Badge`, `Content`, `Footer` |
| `Badge` | `Label`, `Variant` |
| `CodeBlock` | a list of lines |
| `StatTile` | `Value`, `Label`, `Note`, `Variant`, `Image` |
| `StatList` | a list of `StatRow` with `Value`, `Label`, `Note`, `Variant` |
| `CompactList` | a list of `ListRow` with `Count`, `Name`, `Detail` |
| `ListGroup` | `Title`, `Detail`, `Note`, `Content` |
| `ListEntry` | `Title`, `Badge`, `Detail`, `Count`, `Content` |

Variants are `Neutral` (the default), `Info`, `Success`, `Warning` and `Danger`.

Fields of type `any` take text, numbers, a block or HTML of your own. Everything is escaped except
blocks and `template.HTML` from `html/template`. Never put text from outside into `template.HTML`.
Anything with an `HTML() string` method is a block.

## A compact mail

`Compact` puts a report with many entries on one surface:

```go
mailblocks.Document{Title: "Import report", Compact: true, Content: []any{
	mailblocks.Header{Title: "Import report", Subtitle: "12 May, 07:00 to 13 May, 07:00"},
	mailblocks.StatList{
		{Value: 2, Label: "FAILED", Note: "1 supplier", Variant: mailblocks.Danger},
		{Value: 0, Label: "SKIPPED"},
	},
	mailblocks.ListGroup{Title: "NORTHWIND", Detail: "supplier", Note: "1 file", Content: []any{
		mailblocks.ListEntry{
			Title:  "prices.csv",
			Badge:  &mailblocks.Badge{Label: "FAILED", Variant: mailblocks.Danger},
			Detail: "last tried 03:00",
			Count:  "×3",
			Content: []any{
				`Column "price" is missing`,
				mailblocks.CodeBlock{"imports/prices.go:88", "jobs/import_file.go:41"},
			},
		},
	}},
}}
```

`Badge`, `CodeBlock`, `CompactList`, `Header` and text are drawn smaller in it on their own.

## Sending

```go
type ImportReport struct {
	Chart []byte
}

func (m ImportReport) Build(ctx context.Context) mail.Message {
	return mail.Message{
		Subject: "Import report",
		HTML:    m.document().HTML(),
		Inline:  map[string]mail.Attachment{"failed-per-hour": mail.AttachData(m.Chart, "failed-per-hour.png")},
	}
}
```

```go
err := mail.To(user).Queue(ctx, ImportReport{Chart: chart})
```

`cid:` in the image finds the picture by its key in `Inline`. Laravel adds a plain text version made
from the HTML; set `Text` to write your own.

## Templates

The look comes from Cape: `mailblocks/templates.json` is a copy of `src/mail/templates.json` in
`cape-ui`, and is never edited here. With a checkout of `cape-ui`:

```shell
CAPE_UI=/path/to/cape-ui go generate ./mailblocks
CAPE_UI=/path/to/cape-ui go test ./mailblocks
```

The tests check every block against the examples all languages share, and with `CAPE_UI` set also
that both copies are current.
