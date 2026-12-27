package mustache_test

import (
	"testing"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

func TestATemplateIsFilled(t *testing.T) {
	for source, want := range map[string]string{
		"plain":                                        "plain",
		"{{text}}":                                     "&lt;b&gt;&amp;&quot;&#039;",
		"{{{text}}}":                                   `<b>&"'`,
		"{{number}}{{missing}}":                        "7",
		"{{#yes}}a{{/yes}}{{#no}}b{{/no}}":             "a",
		"{{^yes}}a{{/yes}}{{^no}}b{{/no}}":             "b",
		"{{#lines}}[{{.}}]{{/lines}}":                  "[one][&lt;two&gt;]",
		"{{^none}}empty{{/none}}":                      "empty",
		"{{#rows}}{{name}}{{number}}{{/rows}}":         "a7b8",
		"{{#rows}}{{#hidden}}x{{/hidden}}{{/rows}}":    "x",
		"{{#slot}}{{#slot}}{{name}}{{/slot}}{{/slot}}": "inner",
		"{{#text}}{{.}}{{/text}}":                      "&lt;b&gt;&amp;&quot;&#039;",
	} {
		template, err := mustache.Parse(source)
		if err != nil {
			t.Fatal(err)
		}
		got := template.Render(mustache.View{
			"text":   `<b>&"'`,
			"number": 7,
			"yes":    true,
			"no":     false,
			"lines":  []string{"one", "<two>"},
			"none":   []mustache.View{},
			"hidden": true,
			"rows":   []mustache.View{{"name": "a"}, {"name": "b", "number": 8, "hidden": nil}},
			"slot":   mustache.View{"name": "inner"},
		})
		if got != want {
			t.Errorf("%s became %q, want %q", source, got, want)
		}
	}
}

func TestABrokenTemplateIsRefused(t *testing.T) {
	for _, source := range []string{"{{open", "{{}}", "{{#a}}b", "{{#a}}b{{/c}}", "{{/a}}", "{{{raw}}"} {
		if _, err := mustache.Parse(source); err == nil {
			t.Errorf("%q was accepted", source)
		}
	}
}
