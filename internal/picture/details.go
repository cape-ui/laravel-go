package picture

import (
	"image"
	"os"
	"regexp"
	"strings"
)

type Details struct {
	Width   int
	Height  int
	TakenAt string
	Camera  string
}

var (
	exifTime   = regexp.MustCompile(`^(\d{4}):(\d{2}):(\d{2}) (\d{2}:\d{2}:\d{2})`)
	exifOffset = regexp.MustCompile(`^[+-]\d{2}:\d{2}$`)
)

func Inspect(path string) (Details, error) {
	file, err := os.Open(path)
	if err != nil {
		return Details{}, err
	}
	defer file.Close()

	header, _, err := image.DecodeConfig(file)
	if err != nil {
		return Details{}, err
	}

	tags := readExif(path)
	details := Details{
		Width:   header.Width,
		Height:  header.Height,
		TakenAt: takenAt(tags.takenAt, tags.offset),
		Camera:  camera(tags.maker, tags.model),
	}
	if swapsSides(tags.orientation) {
		details.Width, details.Height = details.Height, details.Width
	}

	return details, nil
}

func takenAt(stamp, offset string) string {
	parts := exifTime.FindStringSubmatch(stamp)
	if parts == nil || parts[1] == "0000" {
		return ""
	}
	if !exifOffset.MatchString(offset) {
		offset = ""
	}

	return parts[1] + "-" + parts[2] + "-" + parts[3] + "T" + parts[4] + offset
}

func camera(maker, model string) string {
	if model == "" || maker == "" {
		return maker + model
	}

	brand, _, _ := strings.Cut(maker, " ")
	if strings.HasPrefix(strings.ToLower(model), strings.ToLower(brand)) {
		return model
	}

	return maker + " " + model
}
