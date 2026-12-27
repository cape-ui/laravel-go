package mailblocks_test

import (
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"testing"

	"github.com/cape-ui/laravel-go/mailblocks"
)

type example map[string]json.RawMessage

func TestABlockReturnsTheHTMLEveryLanguageReturns(t *testing.T) {
	file, err := os.ReadFile("testdata/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var shared []struct {
		Name    string
		Example example
		HTML    string
	}
	if err := json.Unmarshal(file, &shared); err != nil {
		t.Fatal(err)
	}
	if len(shared) == 0 {
		t.Fatal("there are no shared examples")
	}

	for _, given := range shared {
		t.Run(given.Name, func(t *testing.T) {
			if got := given.Example.build(t).(mailblocks.Block).HTML(); got != given.HTML {
				t.Errorf("got  %s\nwant %s", got, given.HTML)
			}
		})
	}
}

func TestTheTemplatesAreThoseOfCape(t *testing.T) {
	cape := os.Getenv("CAPE_UI")
	if cape == "" {
		t.Skip("CAPE_UI names no checkout of cape-ui")
	}

	for ours, theirs := range map[string]string{"templates.json": "templates.json", "testdata/examples.json": "examples.json"} {
		got, err := os.ReadFile(ours)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(cape, "src/mail", theirs))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from cape-ui; go generate ./mailblocks fetches it", ours)
		}
	}
}

func (e example) build(t *testing.T) any {
	t.Helper()

	variant := mailblocks.Variant(e.text(t, "variant"))
	switch block := e.text(t, "block"); block {
	case "html":
		return template.HTML(e.text(t, "value"))
	case "document":
		return mailblocks.Document{
			Title: e.text(t, "title"), Preheader: e.text(t, "preheader"), Content: e.parts(t, "content"),
			Footer: e.part(t, "footer"), Lang: e.text(t, "lang"), Compact: e.part(t, "compact") == true,
		}
	case "header":
		return mailblocks.Header{Title: e.part(t, "title"), Subtitle: e.part(t, "subtitle")}
	case "heading":
		return mailblocks.Heading{Text: e.part(t, "text")}
	case "text":
		return mailblocks.Text{Text: e.part(t, "text")}
	case "columns":
		return mailblocks.Columns{Left: e.part(t, "left"), Right: e.part(t, "right")}
	case "image":
		return mailblocks.Image{Src: e.text(t, "src"), Alt: e.text(t, "alt"), Width: decoded[int](t, e["width"])}
	case "badge":
		return mailblocks.Badge{Label: e.part(t, "label"), Variant: variant}
	case "card":
		return mailblocks.Card{Title: e.part(t, "title"), Badge: optional[mailblocks.Badge](t, e, "badge"), Content: e.parts(t, "content"), Footer: e.part(t, "footer")}
	case "codeBlock":
		return decoded[mailblocks.CodeBlock](t, e["lines"])
	case "statTile":
		return mailblocks.StatTile{Value: e.part(t, "value"), Label: e.part(t, "label"), Note: e.part(t, "note"), Variant: variant, Image: optional[mailblocks.Image](t, e, "image")}
	case "statList":
		var list mailblocks.StatList
		for _, row := range decoded[[]example](t, e["rows"]) {
			list = append(list, mailblocks.StatRow{Value: row.part(t, "value"), Label: row.part(t, "label"), Note: row.part(t, "note"), Variant: mailblocks.Variant(row.text(t, "variant"))})
		}

		return list
	case "compactList":
		var list mailblocks.CompactList
		for _, row := range decoded[[]example](t, e["rows"]) {
			list = append(list, mailblocks.ListRow{Count: row.part(t, "count"), Name: row.part(t, "name"), Detail: row.part(t, "detail")})
		}

		return list
	case "listGroup":
		return mailblocks.ListGroup{Title: e.part(t, "title"), Detail: e.part(t, "detail"), Note: e.part(t, "note"), Content: e.parts(t, "content")}
	case "listEntry":
		return mailblocks.ListEntry{Title: e.part(t, "title"), Badge: optional[mailblocks.Badge](t, e, "badge"), Detail: e.part(t, "detail"), Count: e.part(t, "count"), Content: e.parts(t, "content")}
	default:
		t.Fatalf("there is no block %q", block)

		return nil
	}
}

func (e example) text(t *testing.T, key string) string {
	return decoded[string](t, e[key])
}

func (e example) part(t *testing.T, key string) any {
	return partOf(t, e[key])
}

func (e example) parts(t *testing.T, key string) []any {
	var parts []any
	for _, given := range decoded[[]json.RawMessage](t, e[key]) {
		parts = append(parts, partOf(t, given))
	}

	return parts
}

func partOf(t *testing.T, given json.RawMessage) any {
	if len(given) > 0 && given[0] == '{' {
		return decoded[example](t, given).build(t)
	}

	return decoded[any](t, given)
}

func optional[T any](t *testing.T, e example, key string) *T {
	block, ok := e.part(t, key).(T)
	if !ok {
		return nil
	}

	return &block
}

func decoded[T any](t *testing.T, given json.RawMessage) T {
	t.Helper()

	var value T
	if len(given) == 0 {
		return value
	}
	if err := json.Unmarshal(given, &value); err != nil {
		t.Fatal(err)
	}

	return value
}
