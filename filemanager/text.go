package filemanager

import (
	"archive/zip"
	"context"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/process"
)

const (
	maxTextBytes                  = 5_000_000
	minCharactersPerPDFPage       = 30
	minTextWithoutRecognition     = 30
	maxRecognisedPages            = 10
	pdfTextTimeout                = 2 * time.Minute
	pdfPicturesTimeout            = time.Minute
	recognitionTimeout            = 30 * time.Second
	unicodeReplacementForBadBytes = "?"
)

var (
	markup      = regexp.MustCompile(`<[^>]*>`)
	digits      = regexp.MustCompile(`\d+`)
	officeParts = map[string]*regexp.Regexp{
		"docx": regexp.MustCompile(`^word/(document|header\d*|footer\d*|footnotes)\.xml$`),
		"xlsx": regexp.MustCompile(`^xl/(sharedStrings|worksheets/sheet\d+)\.xml$`),
		"pptx": regexp.MustCompile(`^ppt/slides/slide\d+\.xml$`),
		"odt":  regexp.MustCompile(`^content\.xml$`),
		"ods":  regexp.MustCompile(`^content\.xml$`),
		"odp":  regexp.MustCompile(`^content\.xml$`),
	}
)

// ----- Choosing -----

func (m *FileManager) hasText(ctx context.Context, source file) bool {
	return source.isPDF() ||
		strings.HasPrefix(source.MimeType, "text/") ||
		officeParts[strings.ToLower(source.extension())] != nil ||
		(source.isImage() && m.canRecognise(ctx))
}

func (m *FileManager) canRecognise(ctx context.Context) bool {
	return m.cfg.OCR && output(ctx, recognitionTimeout, "which", "tesseract") != ""
}

func (m *FileManager) extractText(ctx context.Context, source file, path string, recognise bool) string {
	recognise = recognise && (source.isPDF() || source.isImage()) && m.canRecognise(ctx)

	var text string
	parts := officeParts[strings.ToLower(source.extension())]
	switch {
	case source.isPDF():
		text = m.pdfText(ctx, path, recognise)
	case parts != nil:
		text = officeText(path, parts)
	case source.isImage():
		if recognise {
			text = m.recognise(ctx, path)
		}
	case strings.HasPrefix(source.MimeType, "text/"):
		text = plainText(path)
	}

	return tidy(text)
}

func tidy(text string) string {
	text = strings.ToValidUTF8(text, unicodeReplacementForBadBytes)
	words := strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == 0 })

	return strings.Join(words, " ")
}

// ----- Reading -----

func plainText(path string) string {
	source, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer source.Close()

	return readLimited(source, maxTextBytes)
}

func readLimited(source io.Reader, limit int64) string {
	content, _ := io.ReadAll(io.LimitReader(source, limit))

	return string(content)
}

func officeText(path string, wanted *regexp.Regexp) string {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer archive.Close()

	var parts []*zip.File
	for _, part := range archive.File {
		if wanted.MatchString(part.Name) {
			parts = append(parts, part)
		}
	}
	slices.SortFunc(parts, func(a, b *zip.File) int {
		return strings.Compare(naturalKey(a.Name), naturalKey(b.Name))
	})

	var text strings.Builder
	for _, part := range parts {
		// A small archive can unpack to a huge document, so what is read altogether has a limit.
		left := maxTextBytes - text.Len()
		if left <= 0 {
			break
		}
		text.WriteString(partText(part, int64(left)))
		text.WriteByte(' ')
	}

	return text.String()
}

func partText(part *zip.File, limit int64) string {
	content, err := part.Open()
	if err != nil {
		return ""
	}
	defer content.Close()

	return html.UnescapeString(markup.ReplaceAllString(readLimited(content, limit), " "))
}

func naturalKey(name string) string {
	return digits.ReplaceAllStringFunc(name, func(number string) string {
		value, _ := strconv.Atoi(number)

		return fmt.Sprintf("%012d", value)
	})
}

// ----- Reading with programs -----

func (m *FileManager) pdfText(ctx context.Context, path string, recognise bool) string {
	text := output(ctx, pdfTextTimeout, "pdftotext", "-enc", "UTF-8", "-q", path, "-")
	pages := max(1, strings.Count(text, "\f"))
	if !recognise || utf8.RuneCountInString(strings.TrimSpace(text)) >= minCharactersPerPDFPage*pages {
		return text
	}

	return text + " " + m.recognisePDF(ctx, path)
}

func (m *FileManager) recognisePDF(ctx context.Context, path string) string {
	directory, err := os.MkdirTemp("", "cape-files-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(directory)

	output(ctx, pdfPicturesTimeout, "pdftoppm", "-r", "150", "-gray", "-png", "-l", strconv.Itoa(maxRecognisedPages), path, filepath.Join(directory, "page"))
	pages, _ := filepath.Glob(filepath.Join(directory, "page*.png"))
	slices.SortFunc(pages, func(a, b string) int { return strings.Compare(naturalKey(a), naturalKey(b)) })

	texts := make([]string, 0, len(pages))
	for _, page := range pages {
		texts = append(texts, m.recognise(ctx, page))
	}

	return strings.Join(texts, " ")
}

func (m *FileManager) recognise(ctx context.Context, picture string) string {
	return output(ctx, recognitionTimeout, "tesseract", picture, "stdout", "-l", m.cfg.OCRLanguages)
}

func output(ctx context.Context, timeout time.Duration, program string, arguments ...string) string {
	result, err := process.Timeout(timeout).Run(ctx, program, arguments...)
	if err != nil || !result.Successful() {
		return ""
	}

	return result.Output
}

// ----- Keeping -----

func (m *FileManager) storeText(ctx context.Context, fileID int64, volume Volume, text string) error {
	path := volume.helperPath(helperText, m.mediaHash(fileID), "txt")
	if text == "" {
		if err := volume.disk().Delete(ctx, path); err != nil {
			return err
		}
		_, err := m.table(contentsTable).WhereEq("file_id", fileID).Delete(ctx)

		return err
	}
	if err := volume.disk().Put(ctx, path, []byte(text)); err != nil {
		return err
	}

	now := date.Now(ctx)
	_, err := m.table(contentsTable).Upsert(ctx,
		[]db.Values{{"file_id": fileID, "text": text, "created_at": now, "updated_at": now}},
		[]string{"file_id"},
		[]string{"text", "updated_at"},
	)

	return err
}
