package filemanager

import (
	"archive/zip"
	"context"
	"io"
	"strings"
	"time"

	"go.laravel.com/lang"
	"go.laravel.com/web"
)

type archiveEntry struct {
	name     string
	volume   Volume
	path     string
	modified time.Time
}

type archive struct {
	m       *FileManager
	entries []archiveEntry
	used    map[string]bool
}

func (m *FileManager) zip(r *web.Request, items selection) (*web.Response, error) {
	packed := &archive{m: m, used: map[string]bool{}}
	for _, item := range items.folders {
		if err := packed.addFolder(r, item, ""); err != nil {
			return nil, err
		}
	}
	for _, item := range items.files {
		if err := packed.addFile(r, item, ""); err != nil {
			return nil, err
		}
	}

	name := lang.Get(r, "Files")
	if len(items.folders) == 1 && len(items.files) == 0 {
		name = entryName(items.folders[0].Name)
	}

	return web.StreamDownload(name+".zip", func(w io.Writer) error { return packed.write(r, w) }), nil
}

func (a *archive) addFolder(ctx context.Context, item folder, prefix string) error {
	volume, err := a.m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	directory := a.unique(prefix+entryName(item.Name), "") + "/"
	a.entries = append(a.entries, archiveEntry{name: directory, volume: volume, modified: valueOr(item.UpdatedAt, time.Time{})})

	children, err := a.m.folders().WhereEq("parent_id", item.ID).OrderBy("name").Get[folder](ctx)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := a.addFolder(ctx, child, directory); err != nil {
			return err
		}
	}
	files, err := a.m.files().WhereEq("folder_id", item.ID).OrderBy("name").Get[file](ctx)
	if err != nil {
		return err
	}
	for _, inside := range files {
		if err := a.addFile(ctx, inside, directory); err != nil {
			return err
		}
	}

	return nil
}

func (a *archive) addFile(ctx context.Context, item file, prefix string) error {
	volume, err := a.m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	if stored, err := existing(ctx, volume, item.Path); err != nil || !stored {
		return err
	}
	base, extension := splitName(entryName(item.Name))
	a.entries = append(a.entries, archiveEntry{
		name:     a.unique(prefix+base, extension),
		volume:   volume,
		path:     *item.Path,
		modified: valueOr(item.UpdatedAt, time.Time{}),
	})

	return nil
}

func (a *archive) unique(base, extension string) string {
	candidate := base + extension
	for number := 2; a.used[candidate]; number++ {
		candidate = numbered(base, number, extension)
	}
	a.used[candidate] = true

	return candidate
}

func (a *archive) write(ctx context.Context, w io.Writer) error {
	packed := zip.NewWriter(w)
	for _, entry := range a.entries {
		if err := entry.write(ctx, packed); err != nil {
			return err
		}
	}

	return packed.Close()
}

func (e archiveEntry) write(ctx context.Context, packed *zip.Writer) error {
	target, err := packed.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: e.modified})
	if err != nil || e.path == "" {
		return err
	}
	source, err := e.volume.disk().ReadStream(ctx, e.path)
	if err != nil {
		return err
	}
	defer source.Close()
	_, err = io.Copy(target, source)

	return err
}

func entryName(name string) string {
	name = strings.TrimSpace(separators.Replace(name))
	if name == "" || name == "." || name == ".." {
		return "untitled"
	}

	return name
}
