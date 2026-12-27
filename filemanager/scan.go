package filemanager

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"path"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
)

type newcomer struct {
	at   location
	path string
}

func (m *FileManager) scanFolder(ctx context.Context, at location) error {
	if !at.volume.Direct {
		return nil
	}

	appeared, vanished, _, err := m.syncLevel(ctx, at)
	if err != nil {
		return err
	}

	return m.reconcile(ctx, at.volume, appeared, vanished)
}

func (m *FileManager) scanTree(ctx context.Context, start location) (int, error) {
	if !start.volume.Direct {
		return 0, nil
	}

	var appeared []newcomer
	var vanished []file
	levels := 0
	for pending := []location{start}; len(pending) > 0; levels++ {
		at := pending[0]
		arrived, gone, children, err := m.syncLevel(ctx, at)
		if err != nil {
			return levels, err
		}
		appeared = append(appeared, arrived...)
		vanished = append(vanished, gone...)
		pending = pending[1:]
		for _, child := range children {
			pending = append(pending, at.inside(&child))
		}
	}

	return levels, m.reconcile(ctx, start.volume, appeared, vanished)
}

func (m *FileManager) syncLevel(ctx context.Context, at location) (appeared []newcomer, vanished []file, children []folder, err error) {
	if children, err = m.syncFolders(ctx, at); err != nil {
		return nil, nil, nil, err
	}

	onDisk, err := visiblePaths(at.volume.disk().Files(ctx, at.directory()))
	if err != nil {
		return nil, nil, nil, err
	}
	known, err := whereNullable(m.table(filesTable).WhereEq("volume", at.volume.Key), "folder_id", at.folderID()).Get[file](ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	recorded := map[string]bool{}
	for _, record := range known {
		current := valueOr(record.Path, "")
		recorded[current] = true
		switch {
		case onDisk[current]:
		case record.DeletedAt != nil:
			if err := m.forgetFile(ctx, record); err != nil {
				return nil, nil, nil, err
			}
		default:
			vanished = append(vanished, record)
		}
	}
	for _, current := range sorted(onDisk) {
		if !recorded[current] {
			appeared = append(appeared, newcomer{at: at, path: current})
		}
	}

	return appeared, vanished, children, nil
}

func (m *FileManager) syncFolders(ctx context.Context, at location) ([]folder, error) {
	onDisk, err := visiblePaths(at.volume.disk().Directories(ctx, at.directory()))
	if err != nil {
		return nil, err
	}
	known, err := whereNullable(m.table(foldersTable).WhereEq("volume", at.volume.Key), "parent_id", at.folderID()).Get[folder](ctx)
	if err != nil {
		return nil, err
	}

	active, trashed := map[string]*folder{}, map[string]bool{}
	for i, record := range known {
		current := valueOr(record.DiskPath, "")
		switch {
		case !onDisk[current]:
			if err := m.forgetFolder(ctx, record); err != nil {
				return nil, err
			}
		case record.DeletedAt != nil:
			trashed[current] = true
		case active[current] == nil:
			active[current] = &known[i]
		}
	}

	var children []folder
	for _, current := range sorted(onDisk) {
		if active[current] == nil && trashed[current] {
			continue
		}
		child := active[current]
		if child == nil {
			child, err = m.createFolderRecord(ctx, db.Values{
				"volume":    at.volume.Key,
				"parent_id": at.folderID(),
				"name":      path.Base(current),
				"disk_path": current,
			})
			if err != nil {
				return nil, err
			}
		}
		children = append(children, *child)
	}

	return children, nil
}

func (m *FileManager) reconcile(ctx context.Context, volume Volume, appeared []newcomer, vanished []file) error {
	for _, arrival := range appeared {
		mark, err := fingerprintOf(ctx, volume, arrival.path)
		if err != nil {
			return err
		}
		previous, err := m.previousRecord(ctx, volume, mark, vanished)
		if err != nil {
			return err
		}
		if previous == nil {
			if err := m.register(ctx, volume, arrival, mark); err != nil {
				return err
			}

			continue
		}

		vanished = slices.DeleteFunc(vanished, func(gone file) bool { return gone.ID == previous.ID })
		err = m.update(ctx, filesTable, previous.ID, db.Values{
			"folder_id": arrival.at.folderID(),
			"path":      arrival.path,
			"name":      path.Base(arrival.path),
		})
		if err != nil {
			return err
		}
	}

	for _, gone := range vanished {
		if err := m.forgetFile(ctx, gone); err != nil {
			return err
		}
	}

	return nil
}

func (m *FileManager) previousRecord(ctx context.Context, volume Volume, mark string, vanished []file) (*file, error) {
	for _, gone := range vanished {
		if valueOr(gone.Fingerprint, "") == mark {
			return &gone, nil
		}
	}

	candidate, err := firstOrNil[file](ctx, m.files().WhereEq("volume", volume.Key).WhereEq("fingerprint", mark))
	if err != nil || candidate == nil || candidate.Path == nil {
		return nil, err
	}
	if exists, err := volume.disk().Exists(ctx, *candidate.Path); err != nil || exists {
		return nil, err
	}

	return candidate, nil
}

func (m *FileManager) register(ctx context.Context, volume Volume, arrival newcomer, mark string) error {
	details, err := volume.disk().Stat(ctx, arrival.path)
	if err != nil {
		return err
	}
	id, err := m.insert(ctx, filesTable, db.Values{
		"volume":      volume.Key,
		"folder_id":   arrival.at.folderID(),
		"name":        path.Base(arrival.path),
		"path":        arrival.path,
		"mime_type":   mimeType(details.ContentType),
		"size":        details.Size,
		"fingerprint": mark,
	})
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, ExtractFileText{FileID: id, WithThumbnail: true})

	return err
}

func (m *FileManager) forgetFolder(ctx context.Context, gone folder) error {
	children, err := m.table(foldersTable).WhereEq("parent_id", gone.ID).Get[folder](ctx)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := m.forgetFolder(ctx, child); err != nil {
			return err
		}
	}
	files, err := m.table(filesTable).WhereEq("folder_id", gone.ID).Get[file](ctx)
	if err != nil {
		return err
	}
	for _, record := range files {
		if err := m.forgetFile(ctx, record); err != nil {
			return err
		}
	}
	_, err = m.table(foldersTable).WhereEq("id", gone.ID).Delete(ctx)

	return err
}

// ----- Fingerprints -----

func fingerprintOf(ctx context.Context, volume Volume, current string) (string, error) {
	details, err := volume.disk().Stat(ctx, current)
	if err != nil {
		return "", err
	}
	if local, err := volume.disk().Path(ctx, current); err == nil {
		if number, ok := inode(local); ok {
			return fmt.Sprintf("inode:%d:%d", number, details.Size), nil
		}
	}

	return fmt.Sprintf("stat:%d:%d", details.Size, details.LastModified.Unix()), nil
}

func (m *FileManager) refreshFingerprint(ctx context.Context, volume Volume, id int64, current string) error {
	if !volume.Direct {
		return nil
	}
	if exists, err := volume.disk().Exists(ctx, current); err != nil || !exists {
		return err
	}
	mark, err := fingerprintOf(ctx, volume, current)
	if err != nil {
		return err
	}

	return m.update(ctx, filesTable, id, db.Values{"fingerprint": mark})
}

// ----- Listings -----

func visiblePaths(listing iter.Seq2[string, error]) (map[string]bool, error) {
	found := map[string]bool{}
	for current, err := range listing {
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(path.Base(current), ".") {
			found[current] = true
		}
	}

	return found, nil
}

func sorted(paths map[string]bool) []string {
	list := make([]string, 0, len(paths))
	for current := range paths {
		list = append(list, current)
	}
	slices.Sort(list)

	return list
}

func isHidden(current string) bool {
	return strings.Contains("/"+current, "/.")
}

func hasFiles(ctx context.Context, disk *storage.Disk, directory string, counts func(current string) bool) (bool, error) {
	for current, err := range disk.AllFiles(ctx, directory) {
		if err != nil {
			return false, err
		}
		if counts(current) {
			return true, nil
		}
	}

	return false, nil
}

func mimeType(contentType string) string {
	base, _, _ := strings.Cut(contentType, ";")

	return cmp.Or(strings.TrimSpace(base), "application/octet-stream")
}

func pathsOf(listing iter.Seq2[string, error]) ([]string, error) {
	var found []string
	for current, err := range listing {
		if err != nil {
			return nil, err
		}
		found = append(found, current)
	}

	return found, nil
}
