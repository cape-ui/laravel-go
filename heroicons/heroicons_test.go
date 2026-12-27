package heroicons_test

import (
	"strings"
	"testing"

	"github.com/cape-ui/laravel-go/heroicons"
)

func TestASetCarriesTheKnownIconsOfEveryStyle(t *testing.T) {
	icons := heroicons.Set([]string{"o-user", "s-user", "m-user", "c-user", "o-user", "o-unknown", "../secret"})

	for name, want := range map[string]heroicons.Icon{
		"o-user": {Box: "0 0 24 24", Stroke: true},
		"s-user": {Box: "0 0 24 24"},
		"m-user": {Box: "0 0 20 20"},
		"c-user": {Box: "0 0 16 16"},
	} {
		got := icons[name]
		if got.Box != want.Box || got.Stroke != want.Stroke || !strings.HasPrefix(got.HTML, "<path") {
			t.Errorf("%s is drawn as %+v", name, got)
		}
	}
	if len(icons) != 4 {
		t.Errorf("got %d icons, want 4", len(icons))
	}
}
