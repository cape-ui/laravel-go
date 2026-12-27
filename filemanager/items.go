package filemanager

import (
	"context"
	"maps"
	"path"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/lang"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

type selection struct {
	folders []folder
	files   []file
}

func (s selection) count() int {
	return len(s.folders) + len(s.files)
}

func (s selection) volumeKeys() []string {
	keys := map[string]bool{}
	for _, item := range s.folders {
		keys[item.Volume] = true
	}
	for _, item := range s.files {
		keys[item.Volume] = true
	}

	return slices.Sorted(maps.Keys(keys))
}

// ----- Creating and renaming folders -----

func (m *FileManager) newFolder(ctx context.Context, given string, at location, userID int64, fallback string) (*folder, error) {
	if given == "" {
		name, err := m.freeFolderName(ctx, lang.Get(ctx, fallback), at)
		if err != nil {
			return nil, err
		}

		return m.createFolder(ctx, at, name, userID)
	}

	name, err := cleanName(ctx, "name", given, at.volume)
	if err != nil {
		return nil, err
	}
	if err := m.ensureFolderNameIsFree(ctx, name, at, nil); err != nil {
		return nil, err
	}

	return m.createFolder(ctx, at, name, userID)
}

func (m *FileManager) renameFolder(ctx context.Context, renaming folder, given string) error {
	volume, err := m.volumeOf(renaming.Volume)
	if err != nil {
		return err
	}
	name, err := cleanName(ctx, "name", given, volume)
	if err != nil {
		return err
	}
	parent, err := m.parentOf(ctx, &renaming)
	if err != nil {
		return err
	}
	at := location{volume: volume, folder: parent}
	if err := m.ensureFolderNameIsFree(ctx, name, at, &renaming); err != nil {
		return err
	}

	return m.moveFolder(ctx, renaming, at, name)
}

// ----- Moving -----

func (m *FileManager) moveItems(ctx context.Context, items selection, target location) error {
	for _, selected := range items.folders {
		// Moving a folder also moves what is selected inside it.
		moving, err := m.folders().WhereEq("id", selected.ID).First[folder](ctx)
		if err != nil {
			return err
		}
		if err := m.refuseInsideItself(ctx, moving, target, "A folder cannot be moved into itself."); err != nil {
			return err
		}
		if err := m.ensureFolderNameIsFree(ctx, moving.Name, target, &moving); err != nil {
			return err
		}
		if err := m.moveFolder(ctx, moving, target, moving.Name); err != nil {
			return err
		}
	}
	for _, selected := range items.files {
		moving, err := m.files().WhereEq("id", selected.ID).First[file](ctx)
		if err != nil {
			return err
		}
		if err := m.moveFile(ctx, moving, target, moving.Name); err != nil {
			return err
		}
	}

	return nil
}

func (m *FileManager) refuseInsideItself(ctx context.Context, item folder, target location, message string) error {
	if target.folder == nil || target.volume.Key != item.Volume {
		return nil
	}
	inside, err := m.descendantIDs(ctx, item.ID)
	if err != nil {
		return err
	}
	if slices.Contains(inside, target.folder.ID) {
		return invalid.Field(ctx, "target_id", message)
	}

	return nil
}

// ----- Copying -----

type copies struct {
	Folders []int64 `json:"folders"`
	Files   []int64 `json:"files"`
}

func (m *FileManager) copyItems(ctx context.Context, items selection, target location, userID int64) (copies, error) {
	made := copies{Folders: []int64{}, Files: []int64{}}
	for _, original := range items.folders {
		if err := m.refuseInsideItself(ctx, original, target, "A folder cannot be copied into itself."); err != nil {
			return made, err
		}
		id, err := m.copyFolder(ctx, original, target, userID)
		if err != nil {
			return made, err
		}
		made.Folders = append(made.Folders, id)
	}
	for _, original := range items.files {
		id, err := m.copyFile(ctx, original, target)
		if err != nil {
			return made, err
		}
		made.Files = append(made.Files, id)
	}

	return made, nil
}

func (m *FileManager) copyFolder(ctx context.Context, original folder, target location, userID int64) (int64, error) {
	children, err := m.folders().WhereEq("parent_id", original.ID).Get[folder](ctx)
	if err != nil {
		return 0, err
	}
	files, err := m.files().WhereEq("folder_id", original.ID).Get[file](ctx)
	if err != nil {
		return 0, err
	}
	name, err := m.freeFolderName(ctx, original.Name, target)
	if err != nil {
		return 0, err
	}
	made, err := m.createFolder(ctx, target, name, userID)
	if err != nil {
		return 0, err
	}

	for _, child := range children {
		if _, err := m.copyFolder(ctx, child, target.inside(made), userID); err != nil {
			return 0, err
		}
	}
	for _, inside := range files {
		if _, err := m.copyFile(ctx, inside, target.inside(made)); err != nil {
			return 0, err
		}
	}

	return made.ID, nil
}

func (m *FileManager) copyFile(ctx context.Context, original file, target location) (int64, error) {
	id, err := m.insert(ctx, filesTable, db.Values{
		"volume":         target.volume.Key,
		"folder_id":      target.folderID(),
		"name":           original.Name,
		"mime_type":      original.MimeType,
		"size":           original.Size,
		"width":          original.Width,
		"height":         original.Height,
		"taken_at":       original.TakenAt,
		"camera":         original.Camera,
		"notes":          original.Notes,
		"uploaded_by_id": original.UploadedByID,
	})
	if err != nil {
		return 0, err
	}
	if err := m.copyStored(ctx, original, id, target); err != nil {
		return 0, err
	}

	return id, m.copyAttachments(ctx, original.ID, id, target.volume)
}

func (m *FileManager) copyStored(ctx context.Context, original file, id int64, target location) error {
	from, err := m.volumeOf(original.Volume)
	if err != nil {
		return err
	}

	values := db.Values{}
	if stored, err := existing(ctx, from, original.Path); err != nil {
		return err
	} else if stored {
		newPath, err := m.pathForNewFile(ctx, id, target, original.Name)
		if err != nil {
			return err
		}
		if err := from.disk().CopyToDisk(ctx, *original.Path, target.volume.disk(), newPath); err != nil {
			return err
		}
		values["path"] = newPath
		if target.volume.Direct {
			values["name"] = path.Base(newPath)
		}
	}
	if stored, err := existing(ctx, from, original.ThumbnailPath); err != nil {
		return err
	} else if stored {
		thumbnail := target.volume.helperPath(helperThumbnails, m.mediaHash(id), storedExtension(*original.ThumbnailPath))
		if err := from.disk().CopyToDisk(ctx, *original.ThumbnailPath, target.volume.disk(), thumbnail); err != nil {
			return err
		}
		values["thumbnail_path"] = thumbnail
	}
	if err := m.update(ctx, filesTable, id, values); err != nil {
		return err
	}
	if newPath, ok := values["path"].(string); ok {
		return m.refreshFingerprint(ctx, target.volume, id, newPath)
	}

	return nil
}

func (m *FileManager) copyAttachments(ctx context.Context, originalID, id int64, volume Volume) error {
	text, err := firstOrNil[struct{ Text string }](ctx, m.table(contentsTable).Select("text").WhereEq("file_id", originalID))
	if err != nil {
		return err
	}
	if text != nil {
		if err := m.storeText(ctx, id, volume, text.Text); err != nil {
			return err
		}
	}

	comments, err := m.table(commentsTable).WhereEq("file_id", originalID).OrderBy("id").Get[comment](ctx)
	if err != nil {
		return err
	}
	for _, original := range comments {
		_, err := m.insert(ctx, commentsTable, db.Values{
			"file_id":    id,
			"user_id":    original.UserID,
			"body":       original.Body,
			"created_at": original.CreatedAt,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func existing(ctx context.Context, volume Volume, stored *string) (bool, error) {
	if stored == nil {
		return false, nil
	}

	return volume.disk().Exists(ctx, *stored)
}

// ----- Estimating -----

type estimate struct {
	Files  int   `json:"files"`
	Bytes  int64 `json:"bytes"`
	Remote bool  `json:"remote"`
}

func (m *FileManager) estimate(ctx context.Context, action string, items selection, target location) (estimate, error) {
	copiesBytes := func(source Volume) bool {
		switch action {
		case "copy":
			return true
		case "move":
			return target.volume.Key != source.Key || source.Direct
		default:
			return source.Direct
		}
	}

	var total estimate
	if action != "rename" {
		total.Remote = !target.volume.isLocal(ctx)
	}
	for _, item := range items.files {
		volume, err := m.volumeOf(item.Volume)
		if err != nil {
			return total, err
		}
		total.Remote = total.Remote || !volume.isLocal(ctx)
		if copiesBytes(volume) {
			total.Files++
			total.Bytes += item.Size
		}
	}
	for _, item := range items.folders {
		volume, err := m.volumeOf(item.Volume)
		if err != nil {
			return total, err
		}
		total.Remote = total.Remote || !volume.isLocal(ctx)
		if copiesBytes(volume) {
			if err := m.addFolder(ctx, &total, volume, item); err != nil {
				return total, err
			}
		}
	}

	return total, nil
}

func (m *FileManager) addFolder(ctx context.Context, total *estimate, volume Volume, item folder) error {
	ids, err := m.descendantIDs(ctx, item.ID)
	if err != nil {
		return err
	}
	known, err := m.files().Select("path", "size").WhereIn("folder_id", ids).Get[struct {
		Path *string
		Size int64
	}](ctx)
	if err != nil {
		return err
	}
	if !volume.Direct || item.DiskPath == nil {
		for _, record := range known {
			total.Files++
			total.Bytes += record.Size
		}

		return nil
	}

	sizes := make(map[string]int64, len(known))
	for _, record := range known {
		sizes[valueOr(record.Path, "")] = record.Size
	}
	for current, err := range volume.disk().AllFiles(ctx, *item.DiskPath) {
		if err != nil {
			return err
		}
		if isHidden(current) {
			continue
		}
		size, ok := sizes[current]
		if !ok {
			if size, err = volume.disk().Size(ctx, current); err != nil {
				return err
			}
		}
		total.Files++
		total.Bytes += size
	}

	return nil
}

// ----- Trash -----

func (m *FileManager) trashItems(ctx context.Context, items selection, userID int64) error {
	discarded := db.Values{"deleted_at": date.Now(ctx), "trash_root": false, "deleted_by_id": userID}
	topmost, err := m.topmost(ctx, items.folders)
	if err != nil {
		return err
	}
	for _, item := range topmost {
		members, err := m.descendantIDs(ctx, item.ID)
		if err != nil {
			return err
		}
		if _, err := m.files().WhereIn("folder_id", members).Update(ctx, maps.Clone(discarded)); err != nil {
			return err
		}
		if _, err := m.folders().WhereIn("id", members).Update(ctx, maps.Clone(discarded)); err != nil {
			return err
		}
		if err := m.update(ctx, foldersTable, item.ID, db.Values{"trash_root": true}); err != nil {
			return err
		}
	}

	discarded["trash_root"] = true
	ids := make([]int64, 0, len(items.files))
	for _, item := range items.files {
		ids = append(ids, item.ID)
	}
	_, err = m.files().WhereIn("id", ids).Update(ctx, discarded)

	return err
}

func (m *FileManager) topmost(ctx context.Context, folders []folder) ([]folder, error) {
	selected := map[int64]bool{}
	for _, item := range folders {
		selected[item.ID] = true
	}

	var topmost []folder
	for _, item := range folders {
		chain, err := m.ancestry(ctx, &item)
		if err != nil {
			return nil, err
		}
		above := chain[:len(chain)-1]
		if !slices.ContainsFunc(above, func(step folder) bool { return selected[step.ID] }) {
			topmost = append(topmost, item)
		}
	}

	return topmost, nil
}
