package filemanager

import (
	"context"
	"path"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/lang"
)

func (m *FileManager) trashed(table string) *db.Query {
	return m.table(table).WhereNotNull("deleted_at").WhereEq("trash_root", true)
}

func (m *FileManager) trashOf(ctx context.Context, volume Volume) (selection, error) {
	folders, err := m.trashed(foldersTable).WhereEq("volume", volume.Key).Get[folder](ctx)
	if err != nil {
		return selection{}, err
	}
	files, err := m.trashed(filesTable).WhereEq("volume", volume.Key).Get[file](ctx)

	return selection{folders: folders, files: files}, err
}

func (m *FileManager) trashCount(ctx context.Context, volume Volume) (int, error) {
	folders, err := m.trashed(foldersTable).WhereEq("volume", volume.Key).Count(ctx)
	if err != nil {
		return 0, err
	}
	files, err := m.trashed(filesTable).WhereEq("volume", volume.Key).Count(ctx)

	return folders + files, err
}

func (m *FileManager) originalPath(ctx context.Context, volume Volume, parentID *int64) ([]string, error) {
	var names []string
	for parentID != nil {
		parent, err := firstOrNil[folder](ctx, m.table(foldersTable).WhereEq("volume", volume.Key).WhereEq("id", *parentID))
		if err != nil {
			return nil, err
		}
		if parent == nil {
			break
		}
		names = append(names, parent.Name)
		parentID = parent.ParentID
	}
	names = append(names, lang.Get(ctx, volume.Name))
	slices.Reverse(names)

	return names, nil
}

func (m *FileManager) trashEntries(ctx context.Context, volume Volume) ([]trashEntry, error) {
	items, err := m.trashOf(ctx, volume)
	if err != nil {
		return nil, err
	}
	var deleters []*int64
	for _, item := range items.folders {
		deleters = append(deleters, item.DeletedByID)
	}
	for _, item := range items.files {
		deleters = append(deleters, item.DeletedByID)
	}
	people, err := m.lookUp(ctx, deleters)
	if err != nil {
		return nil, err
	}

	entries := make([]trashEntry, 0, items.count())
	add := func(entry trashEntry, parentID, deletedByID *int64, deletedAt *time.Time) error {
		entry.DeletedBy, entry.DeletedByAvatar = people.of(deletedByID)
		entry.DeletedAt = formatTime(deletedAt)
		entry.OriginalPath, err = m.originalPath(ctx, volume, parentID)
		entries = append(entries, entry)

		return err
	}
	for _, item := range items.folders {
		if err := add(trashEntry{Type: "folder", ID: item.ID, Name: item.Name}, item.ParentID, item.DeletedByID, item.DeletedAt); err != nil {
			return nil, err
		}
	}
	for _, item := range items.files {
		entry := trashEntry{Type: "file", ID: item.ID, Name: item.Name, Extension: new(strings.ToUpper(item.extension())), Size: &item.Size}
		if err := add(entry, item.FolderID, item.DeletedByID, item.DeletedAt); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(entries, func(a, b trashEntry) int {
		return strings.Compare(valueOr(b.DeletedAt, ""), valueOr(a.DeletedAt, ""))
	})

	return entries, nil
}

// ----- Restoring -----

func (m *FileManager) restore(ctx context.Context, items selection) error {
	for _, item := range items.folders {
		if err := m.restoreFolder(ctx, item); err != nil {
			return err
		}
	}
	for _, item := range items.files {
		if err := m.restoreFile(ctx, item); err != nil {
			return err
		}
	}

	return nil
}

func (m *FileManager) restoreFolder(ctx context.Context, item folder) error {
	volume, err := m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	parent, err := m.activeFolder(ctx, volume, item.ParentID)
	if err != nil {
		return err
	}
	at := location{volume: volume, folder: parent}
	staysInPlace := sameID(at.folderID(), item.ParentID)
	name := item.Name
	if !staysInPlace || !volume.Direct {
		if name, err = m.freeFolderName(ctx, item.Name, at); err != nil {
			return err
		}
	}

	members, err := collectLevels(ctx, item.ID, func() *db.Query {
		return m.table(foldersTable).WhereNotNull("deleted_at").WhereEq("trash_root", false)
	})
	if err != nil {
		return err
	}
	restored := func() db.Values {
		return db.Values{"deleted_at": nil, "trash_root": false, "deleted_by_id": nil}
	}
	if _, err := m.table(foldersTable).WhereIn("id", members).Update(ctx, restored()); err != nil {
		return err
	}
	_, err = m.table(filesTable).WhereNotNull("deleted_at").WhereEq("trash_root", false).WhereIn("folder_id", members).Update(ctx, restored())
	if err != nil {
		return err
	}
	if err := m.update(ctx, foldersTable, item.ID, db.Values{"parent_id": at.folderID(), "name": name}); err != nil {
		return err
	}
	if !volume.Direct || staysInPlace {
		return nil
	}

	return m.relocateDirectory(ctx, volume, item, joinPath(at.directory(), name))
}

func (m *FileManager) restoreFile(ctx context.Context, item file) error {
	volume, err := m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	parent, err := m.activeFolder(ctx, volume, item.FolderID)
	if err != nil {
		return err
	}
	at := location{volume: volume, folder: parent}
	values := db.Values{"folder_id": at.folderID(), "deleted_at": nil, "trash_root": false, "deleted_by_id": nil}
	current := valueOr(item.Path, "")
	if volume.Direct && !sameID(at.folderID(), item.FolderID) {
		target, err := m.freeFilePath(ctx, at, item.Name, item.ID)
		if err != nil {
			return err
		}
		if err := moveOnDisk(ctx, volume, current, target); err != nil {
			return err
		}
		current = target
		values["path"], values["name"] = target, path.Base(target)
	}
	if err := m.update(ctx, filesTable, item.ID, values); err != nil || current == "" {
		return err
	}

	return m.refreshFingerprint(ctx, volume, item.ID, current)
}

func (m *FileManager) activeFolder(ctx context.Context, volume Volume, id *int64) (*folder, error) {
	if id == nil {
		return nil, nil
	}

	return firstOrNil[folder](ctx, m.folders().WhereEq("volume", volume.Key).WhereEq("id", *id))
}

// ----- Deleting for good -----

func (m *FileManager) purge(ctx context.Context, items selection) error {
	for _, item := range items.folders {
		if err := m.purgeFolder(ctx, item); err != nil {
			return err
		}
	}
	for _, item := range items.files {
		// Purging a folder also takes files with it that were thrown away before.
		still, err := m.reloadFile(ctx, item.ID)
		if err != nil {
			return err
		}
		if still != nil {
			if err := m.purgeFile(ctx, *still); err != nil {
				return err
			}
		}
	}

	return nil
}

func (m *FileManager) purgeOlderThan(ctx context.Context, days int) (int, error) {
	cutoff := date.Now(ctx).Add(-time.Duration(days) * 24 * time.Hour)
	folders, err := m.trashed(foldersTable).WhereLt("deleted_at", cutoff).Get[folder](ctx)
	if err != nil {
		return 0, err
	}
	files, err := m.trashed(filesTable).WhereLt("deleted_at", cutoff).Get[file](ctx)
	if err != nil {
		return 0, err
	}

	known := selection{}
	for _, item := range folders {
		if _, ok := m.volume(item.Volume); ok {
			known.folders = append(known.folders, item)
		}
	}
	for _, item := range files {
		if _, ok := m.volume(item.Volume); ok {
			known.files = append(known.files, item)
		}
	}

	return known.count(), db.Transaction(ctx, func(ctx context.Context) error {
		return m.purge(ctx, known)
	})
}

func (m *FileManager) purgeFolder(ctx context.Context, item folder) error {
	volume, err := m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	ids, err := collectLevels(ctx, item.ID, func() *db.Query { return m.table(foldersTable) })
	if err != nil {
		return err
	}
	folders, err := m.table(foldersTable).WhereIn("id", ids).Get[folder](ctx)
	if err != nil {
		return err
	}
	files, err := m.table(filesTable).WhereIn("folder_id", ids).Get[file](ctx)
	if err != nil {
		return err
	}
	for _, inside := range files {
		if err := m.purgeFile(ctx, inside); err != nil {
			return err
		}
	}

	slices.Reverse(ids)
	for _, id := range ids {
		if _, err := m.table(foldersTable).WhereEq("id", id).Delete(ctx); err != nil {
			return err
		}
	}
	if !volume.Direct {
		return nil
	}

	return m.removeDirectories(ctx, volume, folders)
}

func (m *FileManager) removeDirectories(ctx context.Context, volume Volume, folders []folder) error {
	var directories []string
	for _, item := range folders {
		if item.DiskPath != nil {
			directories = append(directories, *item.DiskPath)
		}
	}
	slices.SortFunc(directories, func(a, b string) int { return len(b) - len(a) })

	return onceSaved(ctx, "remove a deleted folder", func(ctx context.Context) error {
		for _, directory := range directories {
			reused, err := m.folders().WhereEq("volume", volume.Key).WhereEq("disk_path", directory).Exists(ctx)
			if err != nil {
				return err
			}
			if reused {
				continue
			}
			// Files added from outside after the folder was thrown away were never part of it.
			if err := removeUnused(ctx, volume, directory, visibleFile); err != nil {
				return err
			}
		}

		return nil
	})
}

func (m *FileManager) purgeFile(ctx context.Context, item file) error {
	volume, err := m.volumeOf(item.Volume)
	if err != nil {
		return err
	}
	shared := false
	if volume.Direct && item.Path != nil {
		shared, err = m.files().WhereEq("volume", volume.Key).WhereEq("path", *item.Path).WhereNe("id", item.ID).Exists(ctx)
		if err != nil {
			return err
		}
	}

	return m.deleteFile(ctx, item, !shared)
}
