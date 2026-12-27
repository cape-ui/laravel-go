package mailblocks_test

import (
	"context"
	"html"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/mail"
	"go.laravel.com/routing"

	"github.com/cape-ui/laravel-go/internal/testapp"
	. "github.com/cape-ui/laravel-go/mailblocks"
)

const hostile = `<script>alert("x")</script>`

var (
	tags = regexp.MustCompile(`<[^>]*>`)
	gaps = regexp.MustCompile(`\s{2,}`)
)

func textsOf(block Block) []string {
	text := html.UnescapeString(tags.ReplaceAllString(strings.ReplaceAll(block.HTML(), "<", " <"), ""))

	return gaps.Split(strings.TrimSpace(text), -1)
}

func TestTextIsEscapedWhereverItIsPlaced(t *testing.T) {
	for name, block := range map[string]Block{
		"document title":     Document{Title: hostile},
		"document content":   Document{Title: "Report", Content: []any{hostile}},
		"document preheader": Document{Title: "Report", Preheader: hostile},
		"document footer":    Document{Title: "Report", Footer: hostile},
		"document language":  Document{Title: "Report", Lang: hostile},
		"header title":       Header{Title: hostile},
		"header subtitle":    Header{Title: "Report", Subtitle: hostile},
		"heading":            Heading{Text: hostile},
		"text":               Text{Text: hostile},
		"column":             Columns{Left: hostile, Right: "Right"},
		"tile value":         StatTile{Value: hostile, Label: "Errors"},
		"tile label":         StatTile{Value: 1, Label: hostile},
		"tile note":          StatTile{Value: 1, Label: "Errors", Note: hostile},
		"image address":      Image{Src: hostile, Alt: "Chart", Width: 100},
		"image description":  Image{Src: "cid:chart", Alt: hostile, Width: 100},
		"badge":              Badge{Label: hostile},
		"card title":         Card{Title: hostile},
		"card content":       Card{Content: []any{hostile}},
		"card footer":        Card{Footer: hostile},
		"first code line":    CodeBlock{hostile},
		"further code line":  CodeBlock{"app/a.go:1", hostile},
		"stat row value":     StatList{{Value: hostile, Label: "Errors"}},
		"stat row label":     StatList{{Value: 1, Label: hostile, Variant: Danger}},
		"stat row note":      StatList{{Value: 1, Label: "Errors", Note: hostile}},
		"group title":        ListGroup{Title: hostile, Content: []any{"Text"}},
		"group detail":       ListGroup{Title: "Daily", Detail: hostile, Content: []any{"Text"}},
		"group note":         ListGroup{Title: "Daily", Note: hostile, Content: []any{"Text"}},
		"group content":      ListGroup{Title: "Daily", Content: []any{hostile}},
		"entry title":        ListEntry{Title: hostile},
		"entry badge":        ListEntry{Title: "Name", Badge: &Badge{Label: hostile}},
		"entry detail":       ListEntry{Title: "Name", Detail: hostile},
		"entry count":        ListEntry{Title: "Name", Count: "×" + hostile},
		"entry content":      ListEntry{Title: "Name", Content: []any{hostile, CodeBlock{hostile}}},
		"compact document":   Document{Title: "Report", Compact: true, Footer: hostile, Content: []any{Header{Title: hostile, Subtitle: hostile}, hostile}},
		"compact list count": ListGroup{Title: "More", Content: []any{CompactList{{Count: "×" + hostile, Name: "Name"}}}},
		"list count":         CompactList{{Count: hostile, Name: "Name"}},
		"list name":          CompactList{{Count: 1, Name: hostile}},
		"list detail":        CompactList{{Count: 1, Name: "Name", Detail: hostile}},
	} {
		got := block.HTML()
		if strings.Contains(got, "<script>") || !strings.Contains(got, "&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;") {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAnUnknownVariantIsDrawnNeutral(t *testing.T) {
	if got, want := (Badge{Label: "New", Variant: hostile}).HTML(), (Badge{Label: "New"}).HTML(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestABlockInsideABlockIsEscapedOnce(t *testing.T) {
	code := CodeBlock{"Table 'orders' <missing>"}
	got := Document{Title: "Report", Content: []any{Columns{Left: Card{Title: "Left", Content: []any{code}}, Right: "Right"}}}.HTML()

	if !strings.Contains(got, code.HTML()) || strings.Contains(got, "&amp;") {
		t.Errorf("got %s", got)
	}
}

func TestReadyMadeHTMLPassesWhenItIsMarkedAsSuch(t *testing.T) {
	link := template.HTML(`See <a href="https://example.test">the log</a>`)

	for _, block := range []Block{Text{Text: link}, Card{Content: []any{link}}} {
		if got := block.HTML(); !strings.Contains(got, string(link)) {
			t.Errorf("got %s", got)
		}
	}
}

func TestInvalidCharactersDoNotSwallowTheText(t *testing.T) {
	if got := textsOf(Text{Text: "Broken \xC3 byte"}); !slices.Equal(got, []string{"Broken \uFFFD byte"}) {
		t.Errorf("got %q", got)
	}
}

func TestPartsAreShownInOrder(t *testing.T) {
	code := CodeBlock{"app/a.go:1", "app/b.go:2"}

	for want, block := range map[string]Block{
		"QueryException|24 times|Table not found|app/a.go:1|app/b.go:2|daily": Card{
			Title: "QueryException", Badge: &Badge{Label: "24 times", Variant: Danger}, Content: []any{"Table not found", code}, Footer: "daily",
		},
		"ERROR|QueryException|last seen 05:41|× 24|Table not found|app/a.go:1|app/b.go:2": ListEntry{
			Title: "QueryException", Badge: &Badge{Label: "ERROR", Variant: Danger}, Detail: "last seen 05:41", Count: "×24", Content: []any{"Table not found", code},
		},
		"QueryException": ListEntry{Title: "QueryException"},
	} {
		if got := strings.Join(textsOf(block), "|"); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestPartsLeftOutLeaveNoGapBehind(t *testing.T) {
	got := Card{Title: "Title", Content: []any{nil, "", CodeBlock{}, CompactList{}}}.HTML()
	if want := (Card{Title: "Title"}).HTML(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := (ListGroup{Title: "DAILY", Content: []any{nil, "", CompactList{}}}).HTML(); got != "" {
		t.Errorf("a group without content is drawn as %s", got)
	}
}

type report struct{}

func (report) Build(context.Context) mail.Message {
	return mail.Message{
		Subject: "Import report",
		HTML: Document{
			Title:     "Import report",
			Preheader: "2 of 48 files failed",
			Content:   []any{Header{Title: "Import report"}, StatTile{Value: 2, Label: "Failed", Image: &Image{Src: "cid:chart", Alt: "Failed per hour", Width: 252}}},
			Footer:    "Sent every morning.",
		}.HTML(),
		Inline: map[string]mail.Attachment{"chart": mail.AttachData([]byte("png"), "chart.png")},
	}
}

func TestADocumentIsSentWithItsPictureAndATextVersion(t *testing.T) {
	client := testapp.New(t, func(*routing.Router) {})

	email, err := mail.Render(client.Context(), report{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(email.HTML, "<!DOCTYPE html>") || !strings.Contains(email.HTML, `src="cid:chart"`) {
		t.Errorf("the HTML is %s", email.HTML)
	}
	if len(email.Attachments) != 1 || email.Attachments[0].ContentID() != "chart" {
		t.Errorf("the attachments are %v", email.Attachments)
	}
	for _, want := range []string{"Import report", "Failed", "Sent every morning."} {
		if !strings.Contains(email.Text, want) {
			t.Errorf("the text version lacks %q:\n%s", want, email.Text)
		}
	}
}
