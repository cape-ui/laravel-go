package filemanager

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/queue"

	"github.com/cape-ui/laravel-go/internal/picture"
)

const (
	thumbnailEdge     = 640
	pdfPreviewTimeout = 30 * time.Second
	heicTimeout       = 30 * time.Second
)

var errNoPreview = errors.New("the first page could not be drawn")

func (m *FileManager) makeThumbnail(ctx context.Context, source file, volume Volume, path string) (string, error) {
	if !source.isImage() && !source.isPDF() {
		return "", nil
	}

	small, err := draw(ctx, source, path)
	if err != nil {
		slog.WarnContext(ctx, "File manager: no thumbnail.", "file", source.ID, "error", err)

		return "", nil
	}
	target := volume.helperPath(helperThumbnails, m.mediaHash(source.ID), small.Extension)

	return target, volume.disk().Put(ctx, target, small.Content)
}

func draw(ctx context.Context, source file, path string) (picture.Thumbnail, error) {
	if !source.isPDF() {
		return picture.MakeThumbnail(path, thumbnailEdge)
	}

	directory, err := os.MkdirTemp("", "cape-files-")
	if err != nil {
		return picture.Thumbnail{}, err
	}
	defer os.RemoveAll(directory)

	page := filepath.Join(directory, "page")
	result, err := process.Timeout(pdfPreviewTimeout).Run(ctx, "pdftoppm", "-f", "1", "-l", "1", "-singlefile", "-png", "-scale-to", strconv.Itoa(thumbnailEdge), path, page)
	if err != nil {
		return picture.Thumbnail{}, err
	}
	if !result.Successful() {
		return picture.Thumbnail{}, errNoPreview
	}

	return picture.MakeThumbnail(page+".png", thumbnailEdge)
}

func inspect(source file, path string) db.Values {
	if !source.isImage() {
		return nil
	}
	details, err := picture.Inspect(path)
	if err != nil {
		return nil
	}

	values := db.Values{"width": details.Width, "height": details.Height}
	if details.TakenAt != "" {
		values["taken_at"] = details.TakenAt
	}
	if details.Camera != "" {
		values["camera"] = details.Camera
	}

	return values
}

func withReadablePicture(ctx context.Context, source file, path string, use func(path string) error) error {
	if !source.isHEIC() {
		return use(path)
	}

	directory, err := os.MkdirTemp("", "cape-files-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)

	_, err = process.Timeout(heicTimeout).Run(ctx, "heif-convert", "-q", "90", path, filepath.Join(directory, "picture.jpg"))
	// A file with several pictures becomes picture-1.jpg, picture-2.jpg and so on.
	pictures, _ := filepath.Glob(filepath.Join(directory, "picture*.jpg"))
	if err != nil || len(pictures) == 0 {
		slog.WarnContext(ctx, "File manager: the HEIC picture could not be read.", "file", source.ID, "error", err)

		return nil
	}

	return use(pictures[0])
}

func (m *FileManager) addPreview(ctx context.Context, source file, volume Volume, path string) error {
	return withReadablePicture(ctx, source, path, func(path string) error {
		return m.storePreview(ctx, source, volume, path)
	})
}

func (m *FileManager) storePreview(ctx context.Context, source file, volume Volume, path string) error {
	values := db.Values{}
	thumbnail, err := m.makeThumbnail(ctx, source, volume, path)
	if err != nil {
		return err
	}
	if thumbnail != "" {
		values["thumbnail_path"] = thumbnail
	}
	for column, value := range inspect(source, path) {
		values[column] = value
	}
	if len(values) == 0 {
		return nil
	}

	return m.update(ctx, filesTable, source.ID, values)
}

func withLocalCopy(ctx context.Context, volume Volume, stored string, use func(path string) error) error {
	if stored == "" {
		return nil
	}
	if exists, err := volume.disk().Exists(ctx, stored); err != nil || !exists {
		return err
	}
	if local, err := volume.disk().Path(ctx, stored); err == nil {
		return use(local)
	}

	source, err := volume.disk().ReadStream(ctx, stored)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.CreateTemp("", "cape-files-")
	if err != nil {
		return err
	}
	defer os.Remove(target.Name())
	_, err = io.Copy(target, source)
	if err := errors.Join(err, target.Close()); err != nil {
		return err
	}

	return use(target.Name())
}

// ----- In the background -----

type ExtractFileText struct {
	FileID        int64
	WithThumbnail bool
}

func (ExtractFileText) JobName() string { return "cape.files.extract-text" }

func (ExtractFileText) JobOptions() queue.Options {
	// Stays below the 90 seconds after which a queue hands a job out again, or a slow text recognition would run twice.
	return queue.Options{Tries: 1, Timeout: 85 * time.Second}
}

func (j ExtractFileText) Handle(ctx context.Context) error {
	m := From(ctx)
	source, err := firstOrNil[file](ctx, m.files().WhereEq("id", j.FileID))
	if err != nil || source == nil {
		return err
	}
	volume, err := m.volumeOf(source.Volume)
	if err != nil {
		return err
	}

	return withLocalCopy(ctx, volume, valueOr(source.Path, ""), func(path string) error {
		if j.WithThumbnail && source.ThumbnailPath == nil {
			if err := m.addPreview(ctx, *source, volume, path); err != nil {
				return err
			}
		}
		if !m.cfg.ExtractText {
			return nil
		}

		return m.storeText(ctx, source.ID, volume, m.extractText(ctx, *source, path, true))
	})
}
