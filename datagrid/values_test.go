package datagrid_test

import (
	"strings"
	"testing"

	"github.com/cape-ui/laravel-go/datagrid"
)

type status string

func TestAFieldKeepsWhatFitsAndDropsTheRest(t *testing.T) {
	sizes := datagrid.OneOf("perPage", []int{30, 50})
	statuses := datagrid.OneOf("status", []status{"open", "paid"})
	columns := datagrid.KeyList("cols", []string{"number", "total"})

	for name, check := range map[string]struct {
		field datagrid.Field
		given any
		want  any
	}{
		"text is trimmed":                    {datagrid.Text("q"), "  acme ", "acme"},
		"text is cut":                        {datagrid.TextUpTo("q", 3), "Übung", "Übu"},
		"text is cut at 100":                 {datagrid.Text("q"), strings.Repeat("x", 101), strings.Repeat("x", 100)},
		"blank text is dropped":              {datagrid.Text("q"), " ", nil},
		"a list is no text":                  {datagrid.Text("q"), []any{"x"}, nil},
		"an id":                              {datagrid.ID("customer"), float64(7), 7},
		"an id as text":                      {datagrid.ID("customer"), "7", 7},
		"zero is no id":                      {datagrid.ID("customer"), float64(0), nil},
		"a flag that is on":                  {datagrid.Flag("overdue"), true, 1},
		"a flag that is on, as text":         {datagrid.Flag("overdue"), "on", 1},
		"a flag that is off":                 {datagrid.Flag("overdue"), "0", nil},
		"a tristate that is off":             {datagrid.Tristate("sent"), float64(0), "0"},
		"a tristate that is on":              {datagrid.Tristate("sent"), true, "1"},
		"a tristate not asked":               {datagrid.Tristate("sent"), "", nil},
		"a day":                              {datagrid.Date("from"), "2026-12-27", "2026-12-27"},
		"no day":                             {datagrid.Date("from"), "27.12.2026", nil},
		"a number on offer":                  {sizes, float64(50), 50},
		"a number not on offer":              {sizes, float64(70), nil},
		"a text is not the number":           {sizes, "50", nil},
		"a named type on offer":              {statuses, "open", status("open")},
		"a named type not on offer":          {statuses, "draft", nil},
		"known keys, each once":              {columns, "total, secret,number,total", "total,number"},
		"no known key":                       {columns, "secret", nil},
		"nothing given":                      {columns, nil, nil},
		"a number is no choice of its texts": {datagrid.OneOf("flag", []string{"1"}), float64(1), nil},
	} {
		t.Run(name, func(t *testing.T) {
			assertCast(t, check.field.Cast, check.given, check.want)
		})
	}
}

func TestASettingIsKeptInTheShapeItPromises(t *testing.T) {
	columns := datagrid.Columns("number", "total")
	size := datagrid.Number("perPage", 10, 100, 30)
	density := datagrid.Choice("rows", []int{1, 2}, 1)

	for name, check := range map[string]struct {
		setting datagrid.Setting
		given   any
		want    any
	}{
		"columns keep their order":     {columns, "-total, number,-total", "-total,number"},
		"no columns mean the defaults": {columns, nil, ""},
		"an unknown column":            {columns, "-total,secret", nil},
		"a number":                     {size, float64(50), 50},
		"a number as text":             {size, "50", 50},
		"a number too high":            {size, float64(101), nil},
		"no number":                    {size, "many", nil},
		"nothing":                      {size, nil, nil},
		"a choice as text":             {density, "2", 2},
		"no choice":                    {density, float64(3), nil},
		"on":                           {datagrid.Toggle("dense", false), "yes", true},
		"off":                          {datagrid.Toggle("dense", true), false, false},
		"neither on nor off":           {datagrid.Toggle("dense", true), "maybe", nil},
	} {
		t.Run(name, func(t *testing.T) {
			assertCast(t, check.setting.Cast, check.given, check.want)
		})
	}
}

func assertCast(t *testing.T, cast func(any) (any, bool), given, want any) {
	t.Helper()

	got, ok := cast(given)
	if ok != (want != nil) || ok && got != want {
		t.Fatalf("%#v became %#v (%t), want %#v", given, got, ok, want)
	}
}
