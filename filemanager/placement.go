package filemanager

import (
	"context"
	"log/slog"
	"path"
	"strings"

	"go.laravel.com/db"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

// ----- Creating -----

func (m *FileManager) createFolder(ctx context.Context, parent location, name string, userID int64) (*folder, error) {
	values := db.Values{
		"volume":        parent.volume.Key,
		"parent_id":     parent.folderID(),
		"name":          name,
		"created_by_id": userID,
	}
	if parent.volume.Direct {
		target, err := m.freeDirectory(ctx, parent, name)
		if err != nil {
			return nil, err
		}
		if err := parent.volume.disk().MakeDirectory(ctx, target); err != nil {
			return nil, err
		}
		values["disk_path"] = target
		values["name"] = path.Base(target)
	}

	return m.createFolderRecord(ctx, values)
}

func (m *FileManager) freeDirectory(ctx context.Context, parent location, name string) (string, error) {
	target := joinPath(parent.directory(), name)
	for number := 2; ; number++ {
		held, err := m.table(foldersTable).
			WhereNotNull("deleted_at").
			WhereEq("volume", parent.volume.Key).
			WhereEq("disk_path", target).
			Exists(ctx)
		if err != nil {
			return "", err
		}
		if !held {
			return target, checkPathLength(ctx, "name", target, maxFolderPathLength)
		}
		target = joinPath(parent.directory(), numbered(name, number, ""))
	}
}

func (m *FileManager) freeFilePath(ctx context.Context, at location, name string, exceptID int64) (string, error) {
	base, extension := splitName(name)
	candidate := joinPath(at.directory(), name)
	for number := 2; ; number++ {
		taken, err := m.files().WhereEq("volume", at.volume.Key).WhereEq("path", candidate).WhereNe("id", exceptID).Exists(ctx)
		if err != nil {
			return "", err
		}
		if !taken {
			if taken, err = occupiedOnDisk(ctx, at.volume, candidate); err != nil {
				return "", err
			}
		}
		if !taken {
			return candidate, checkPathLength(ctx, "name", candidate, maxFilePathLength)
		}
		candidate = joinPath(at.directory(), numbered(base, number, extension))
	}
}

func (m *FileManager) pathForNewFile(ctx context.Context, id int64, at location, name string) (string, error) {
	if !at.volume.Direct {
		return m.mediaPath(id, name), nil
	}

	return m.freeFilePath(ctx, at, name, id)
}

// ----- Moving files -----

func (m *FileManager) moveFile(ctx context.Context, moving file, target location, name string) error {
	from, err := m.volumeOf(moving.Volume)
	if err != nil {
		return err
	}
	place := db.Values{"folder_id": target.folderID(), "name": name}
	staysHere := target.volume.Direct && valueOr(moving.Path, "") == joinPath(target.directory(), name)
	if from.Key == target.volume.Key && (!target.volume.Direct || staysHere) {
		return m.update(ctx, filesTable, moving.ID, place)
	}

	newPath, err := m.pathForNewFile(ctx, moving.ID, target, name)
	if err != nil {
		return err
	}
	if target.volume.Direct {
		place["name"] = path.Base(newPath)
	}
	place["volume"] = target.volume.Key
	place["path"] = newPath

	if from.Key == target.volume.Key {
		err = moveOnDisk(ctx, from, valueOr(moving.Path, ""), newPath)
	} else {
		err = m.carryOver(ctx, moving, from, target.volume, newPath, place)
	}
	if err != nil {
		return err
	}
	if err := m.update(ctx, filesTable, moving.ID, place); err != nil {
		return err
	}

	return m.refreshFingerprint(ctx, target.volume, moving.ID, newPath)
}

func moveOnDisk(ctx context.Context, volume Volume, oldPath, newPath string) error {
	if oldPath == "" || oldPath == newPath {
		return nil
	}
	if exists, err := volume.disk().Exists(ctx, oldPath); err != nil || !exists {
		return err
	}

	return volume.disk().Move(ctx, oldPath, newPath)
}

func (m *FileManager) carryOver(ctx context.Context, moving file, from, to Volume, newPath string, place db.Values) error {
	hash := m.mediaHash(moving.ID)
	oldPath := valueOr(moving.Path, "")
	err := carry(ctx, from, oldPath, to, newPath, func(ctx context.Context) error {
		return m.removeOriginal(ctx, from, moving.ID, oldPath)
	})
	if err != nil {
		return err
	}
	if oldThumbnail := valueOr(moving.ThumbnailPath, ""); oldThumbnail != "" {
		thumbnail := to.helperPath(helperThumbnails, hash, storedExtension(oldThumbnail))
		if err := carry(ctx, from, oldThumbnail, to, thumbnail, remove(from, oldThumbnail)); err != nil {
			return err
		}
		place["thumbnail_path"] = thumbnail
	}

	oldText := from.helperPath(helperText, hash, "txt")

	return carry(ctx, from, oldText, to, to.helperPath(helperText, hash, "txt"), remove(from, oldText))
}

func remove(from Volume, path string) func(ctx context.Context) error {
	return func(ctx context.Context) error { return from.disk().Delete(ctx, path) }
}

func carry(ctx context.Context, from Volume, oldPath string, to Volume, newPath string, removeOld func(ctx context.Context) error) error {
	// Two volumes may share a disk; the file then already lies where it should and must not be deleted.
	if oldPath == "" || (from.Disk == to.Disk && oldPath == newPath) {
		return nil
	}
	if exists, err := from.disk().Exists(ctx, oldPath); err != nil || !exists {
		return err
	}
	if err := from.disk().CopyToDisk(ctx, oldPath, to.disk(), newPath); err != nil {
		return err
	}

	return onceSaved(ctx, "remove a moved file", removeOld)
}

// ----- Moving folders -----

func (m *FileManager) moveFolder(ctx context.Context, moving folder, target location, name string) error {
	from, err := m.volumeOf(moving.Volume)
	if err != nil {
		return err
	}
	place := db.Values{"parent_id": target.folderID(), "name": name}
	if from.Key == target.volume.Key {
		if from.Direct {
			if err := m.relocateDirectory(ctx, from, moving, joinPath(target.directory(), name)); err != nil {
				return err
			}
			place["name"] = separators.Replace(name)
		}

		return m.update(ctx, foldersTable, moving.ID, place)
	}

	// Files that exist only on the disk would be left behind otherwise; every one needs a record first.
	if _, err := m.scanTree(ctx, location{volume: from, folder: &moving}); err != nil {
		return err
	}
	if err := m.relocateTree(ctx, moving, target, name); err != nil {
		return err
	}
	if !from.Direct || moving.DiskPath == nil {
		return nil
	}

	return onceSaved(ctx, "remove a moved folder", func(ctx context.Context) error {
		return removeUnused(ctx, from, *moving.DiskPath, anyFile)
	})
}

func (m *FileManager) relocateTree(ctx context.Context, moving folder, target location, name string) error {
	values := db.Values{"volume": target.volume.Key, "parent_id": target.folderID(), "name": name, "disk_path": nil}
	moved := moving
	moved.Volume, moved.ParentID, moved.Name, moved.DiskPath = target.volume.Key, target.folderID(), name, nil
	if target.volume.Direct {
		directory := joinPath(target.directory(), name)
		if err := checkPathLength(ctx, "name", directory, maxFolderPathLength); err != nil {
			return err
		}
		if err := target.volume.disk().MakeDirectory(ctx, directory); err != nil {
			return err
		}
		moved.DiskPath = &directory
		values["disk_path"] = directory
		values["name"] = path.Base(directory)
	}
	if err := m.update(ctx, foldersTable, moving.ID, values); err != nil {
		return err
	}

	files, err := m.files().WhereEq("folder_id", moving.ID).Get[file](ctx)
	if err != nil {
		return err
	}
	for _, inside := range files {
		if err := m.moveFile(ctx, inside, target.inside(&moved), inside.Name); err != nil {
			return err
		}
	}
	children, err := m.folders().WhereEq("parent_id", moving.ID).Get[folder](ctx)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := m.relocateTree(ctx, child, target.inside(&moved), child.Name); err != nil {
			return err
		}
	}

	return nil
}

func (m *FileManager) relocateDirectory(ctx context.Context, volume Volume, moving folder, newPrefix string) error {
	oldPrefix := valueOr(moving.DiskPath, "")
	if oldPrefix == "" || oldPrefix == newPrefix {
		return nil
	}
	if err := checkPathLength(ctx, "name", newPrefix, maxFolderPathLength); err != nil {
		return err
	}

	disk := volume.disk()
	if err := disk.MakeDirectory(ctx, newPrefix); err != nil {
		return err
	}
	directories, err := pathsOf(disk.AllDirectories(ctx, oldPrefix))
	if err != nil {
		return err
	}
	for _, directory := range directories {
		if err := disk.MakeDirectory(ctx, newPrefix+strings.TrimPrefix(directory, oldPrefix)); err != nil {
			return err
		}
	}
	files, err := pathsOf(disk.AllFiles(ctx, oldPrefix))
	if err != nil {
		return err
	}
	for _, current := range files {
		if err := disk.Move(ctx, current, newPrefix+strings.TrimPrefix(current, oldPrefix)); err != nil {
			return err
		}
	}
	if err := removeUnused(ctx, volume, oldPrefix, anyFile); err != nil {
		return err
	}

	return m.rewritePrefix(ctx, moving, oldPrefix, newPrefix)
}

func (m *FileManager) rewritePrefix(ctx context.Context, moved folder, oldPrefix, newPrefix string) error {
	directory := newPrefix + strings.TrimPrefix(valueOr(moved.DiskPath, ""), oldPrefix)
	if err := m.update(ctx, foldersTable, moved.ID, db.Values{"disk_path": directory}); err != nil {
		return err
	}

	files, err := m.table(filesTable).WhereEq("folder_id", moved.ID).Get[file](ctx)
	if err != nil {
		return err
	}
	for _, inside := range files {
		current := newPrefix + strings.TrimPrefix(valueOr(inside.Path, ""), oldPrefix)
		if err := checkPathLength(ctx, "name", current, maxFilePathLength); err != nil {
			return err
		}
		if err := m.update(ctx, filesTable, inside.ID, db.Values{"path": current}); err != nil {
			return err
		}
	}
	children, err := m.table(foldersTable).WhereEq("parent_id", moved.ID).Get[folder](ctx)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := m.rewritePrefix(ctx, child, oldPrefix, newPrefix); err != nil {
			return err
		}
	}

	return nil
}

// ----- Deleting -----

func (m *FileManager) forgetFile(ctx context.Context, gone file) error {
	return m.deleteFile(ctx, gone, false)
}

func (m *FileManager) deleteFile(ctx context.Context, gone file, withOriginal bool) error {
	volume, err := m.volumeOf(gone.Volume)
	if err != nil {
		return err
	}
	if _, err := m.table(filesTable).WhereEq("id", gone.ID).Delete(ctx); err != nil {
		return err
	}

	return onceSaved(ctx, "remove a deleted file", func(ctx context.Context) error {
		obsolete := []string{volume.helperPath(helperText, m.mediaHash(gone.ID), "txt")}
		if gone.ThumbnailPath != nil {
			obsolete = append(obsolete, *gone.ThumbnailPath)
		}
		if err := volume.disk().DeleteMany(ctx, obsolete); err != nil || gone.Path == nil || !withOriginal {
			return err
		}

		return m.removeOriginal(ctx, volume, gone.ID, *gone.Path)
	})
}

func (m *FileManager) removeOriginal(ctx context.Context, volume Volume, id int64, stored string) error {
	// Before 1.2.1, laravel-php could give several files one path or one directory.
	shared, err := m.table(filesTable).WhereEq("volume", volume.Key).WhereEq("path", stored).WhereNe("id", id).Exists(ctx)
	if err != nil || shared {
		return err
	}
	if err := volume.disk().Delete(ctx, stored); err != nil || volume.Direct {
		return err
	}

	return removeUnused(ctx, volume, path.Dir(stored), anyFile)
}

func anyFile(string) bool { return true }

func visibleFile(current string) bool { return !isHidden(current) }

func removeUnused(ctx context.Context, volume Volume, directory string, counts func(current string) bool) error {
	if directory == "" || directory == "." || directory == volume.root() {
		return nil
	}
	if used, err := hasFiles(ctx, volume.disk(), directory, counts); err != nil || used {
		return err
	}

	return volume.disk().DeleteDirectory(ctx, directory)
}

func onceSaved(ctx context.Context, task string, work func(ctx context.Context) error) error {
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		if err := work(ctx); err != nil {
			slog.WarnContext(ctx, "File manager: could not "+task+".", "error", err)
		}

		return nil
	})
}

// ----- Names in use -----

func (m *FileManager) ensureFolderNameIsFree(ctx context.Context, name string, at location, except *folder) error {
	query := m.foldersAt(at).WhereEq("name", name)
	if except != nil {
		query = query.WhereNe("id", except.ID)
	}
	taken, err := query.Exists(ctx)
	if err != nil {
		return err
	}
	if !taken && at.volume.Direct {
		target := joinPath(at.directory(), name)
		if except == nil || valueOr(except.DiskPath, "") != target || except.Volume != at.volume.Key {
			if taken, err = occupiedOnDisk(ctx, at.volume, target); err != nil {
				return err
			}
		}
	}
	if taken {
		return invalid.Field(ctx, "name", "A folder with this name already exists here.")
	}

	return nil
}
