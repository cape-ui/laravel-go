package datagrid

import (
	"regexp"
	"slices"
	"strings"
)

const defaultTextLength = 100

var day = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type Field struct {
	Key  string
	Cast func(value any) (any, bool)
}

func Text(key string) Field {
	return TextUpTo(key, defaultTextLength)
}

func TextUpTo(key string, length int) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		text, _ := textOf(value)
		text = truncated(text, length)

		return text, text != ""
	}}
}

func ID(key string) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		number, ok := wholeNumber(value)

		return number, ok && number > 0
	}}
}

func Flag(key string) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		on, _ := truth(value)

		return 1, on
	}}
}

func Tristate(key string) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		text, _ := textOf(value)

		return text, text == "0" || text == "1"
	}}
}

func Date(key string) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		text, _ := textOf(value)

		return text, day.MatchString(text)
	}}
}

func OneOf[T comparable](key string, options []T) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		option, ok := optionFor(options, value)

		return option, ok && sameKind(option, value)
	}}
}

func KeyList(key string, options []string) Field {
	return Field{Key: key, Cast: func(value any) (any, bool) {
		text, _ := textOf(value)

		var kept []string
		for _, entry := range entries(text) {
			if slices.Contains(options, entry) && !slices.Contains(kept, entry) {
				kept = append(kept, entry)
			}
		}

		return strings.Join(kept, ","), len(kept) > 0
	}}
}
