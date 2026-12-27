package datagrid

import (
	"slices"
	"strings"
)

type Setting struct {
	Key     string
	Default any
	Cast    func(value any) (any, bool)
}

// A column choice holds the deviations from the defaults, so that columns added later still show up.
func Columns(keys ...string) Setting {
	return Setting{Key: "columns", Default: "", Cast: func(value any) (any, bool) {
		if value == nil {
			return "", true
		}
		text, ok := textOf(value)
		if !ok {
			return nil, false
		}

		var chosen []string
		for _, entry := range entries(text) {
			if !slices.Contains(keys, strings.TrimLeft(entry, "-")) {
				return nil, false
			}
			if !slices.Contains(chosen, entry) {
				chosen = append(chosen, entry)
			}
		}

		return strings.Join(chosen, ","), true
	}}
}

func Choice[T comparable](key string, options []T, fallback T) Setting {
	return Setting{Key: key, Default: fallback, Cast: func(value any) (any, bool) {
		return optionFor(options, value)
	}}
}

func Number(key string, low, high, fallback int) Setting {
	return Setting{Key: key, Default: fallback, Cast: func(value any) (any, bool) {
		number, ok := wholeNumber(value)

		return number, ok && number >= low && number <= high
	}}
}

func Toggle(key string, fallback bool) Setting {
	return Setting{Key: key, Default: fallback, Cast: func(value any) (any, bool) {
		return truth(value)
	}}
}
