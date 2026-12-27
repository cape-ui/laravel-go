package filemanager

import (
	"context"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

const (
	maxNameLength       = 255
	maxFolderPathLength = 1000
	maxFilePathLength   = 500
)

var separators = strings.NewReplacer("/", "-", `\`, "-")

func cleanName(ctx context.Context, field, given string, volume Volume) (string, error) {
	name := strings.TrimSpace(given)
	if name == "" || name == "." || name == ".." || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", invalid.Field(ctx, field, "This name cannot be used.")
	}
	// Names starting with a dot are hidden on a real folder and would vanish from the list at once.
	if volume.Direct && strings.HasPrefix(name, ".") {
		return "", invalid.Field(ctx, field, "A name cannot start with a dot here.")
	}
	if utf8.RuneCountInString(name) > maxNameLength || (volume.Direct && len(name) > maxNameLength) {
		return "", invalid.Field(ctx, field, "This name is too long.")
	}

	return name, nil
}

func folderSteps(relative string) []string {
	var steps []string
	for step := range strings.SplitSeq(strings.ReplaceAll(relative, `\`, "/"), "/") {
		step = strings.TrimSpace(step)
		if step != "" && step != "." && step != ".." {
			steps = append(steps, step)
		}
	}

	return steps
}

func joinPath(directory, name string) string {
	return strings.TrimLeft(directory+"/"+separators.Replace(name), "/")
}

func checkPathLength(ctx context.Context, field, target string, limit int) error {
	if utf8.RuneCountInString(target) > limit {
		return invalid.Field(ctx, field, "The folders above make this path too long.")
	}

	return nil
}

func splitName(name string) (base, extension string) {
	extension = path.Ext(name)
	if extension == "." || extension == name {
		return name, ""
	}

	return strings.TrimSuffix(name, extension), extension
}

func numbered(base string, number int, extension string) string {
	return base + " " + strconv.Itoa(number) + extension
}
