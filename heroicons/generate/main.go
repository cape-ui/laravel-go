package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cape-ui/laravel-go/heroicons"
)

var (
	viewBox = regexp.MustCompile(`viewBox="([^"]+)"`)
	inner   = regexp.MustCompile(`(?s)<svg[^>]*>(.*)</svg>`)
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: generate <directory with SVG files>")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(directory string) error {
	files, err := filepath.Glob(filepath.Join(directory, "*.svg"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no SVG files in %s", directory)
	}

	icons := make(map[string]heroicons.Icon, len(files))
	for _, file := range files {
		svg, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		icons[strings.TrimSuffix(filepath.Base(file), ".svg")] = definition(string(svg))
	}

	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(icons); err != nil {
		return err
	}

	return os.WriteFile("icons.json", encoded.Bytes(), 0o644)
}

func definition(svg string) heroicons.Icon {
	icon := heroicons.Icon{Box: "0 0 24 24", Stroke: strings.Contains(svg, `stroke="currentColor"`)}
	if match := viewBox.FindStringSubmatch(svg); match != nil {
		icon.Box = match[1]
	}
	if match := inner.FindStringSubmatch(svg); match != nil {
		icon.HTML = strings.TrimSpace(match[1])
	}

	return icon
}
