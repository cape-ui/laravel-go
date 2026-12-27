package datagrid

import (
	"math"
	"reflect"
	"strconv"
	"strings"
)

// PHP compared scalars as text, where true is "1" and false is "", and stored values follow that.
func textOf(value any) (string, bool) {
	scalar := reflect.ValueOf(value)

	switch {
	case !scalar.IsValid():
		return "", false
	case scalar.Kind() == reflect.String:
		return scalar.String(), true
	case scalar.Kind() == reflect.Bool:
		if scalar.Bool() {
			return "1", true
		}

		return "", true
	case scalar.CanInt():
		return strconv.FormatInt(scalar.Int(), 10), true
	case scalar.CanUint():
		return strconv.FormatUint(scalar.Uint(), 10), true
	case scalar.CanFloat():
		return strconv.FormatFloat(scalar.Float(), 'f', -1, 64), true
	default:
		return "", false
	}
}

func wholeNumber(value any) (int, bool) {
	text, ok := textOf(value)
	if !ok {
		return 0, false
	}

	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(number) || math.Abs(number) > 1<<53 {
		return 0, false
	}

	return int(number), true
}

func truth(value any) (on, ok bool) {
	text, ok := textOf(value)
	if !ok {
		return false, false
	}

	switch strings.ToLower(strings.TrimSpace(text)) {
	case "1", "true", "on", "yes":
		return true, true
	case "", "0", "false", "off", "no":
		return false, true
	default:
		return false, false
	}
}

func sameKind(option, value any) bool {
	return reflect.ValueOf(option).Kind() == reflect.String == (reflect.ValueOf(value).Kind() == reflect.String) &&
		(reflect.ValueOf(option).Kind() == reflect.Bool) == (reflect.ValueOf(value).Kind() == reflect.Bool)
}

func optionFor[T comparable](options []T, value any) (any, bool) {
	given, ok := textOf(value)
	if !ok {
		return nil, false
	}

	for _, option := range options {
		if text, _ := textOf(option); text == given {
			return option, true
		}
	}

	return nil, false
}

func truncated(text string, length int) string {
	runes := []rune(strings.TrimSpace(text))

	return string(runes[:min(len(runes), length)])
}

func entries(list string) []string {
	var kept []string
	for entry := range strings.SplitSeq(list, ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			kept = append(kept, entry)
		}
	}

	return kept
}
