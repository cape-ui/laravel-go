package filemanager

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/signedin"
)

var (
	errForbidden = web.Errorf(http.StatusForbidden, "This action is unauthorized.")
	errNotFound  = web.Errorf(http.StatusNotFound, "Not found.")
)

type visitor struct {
	id          int64
	volumes     []Volume
	writable    map[string]bool
	mayTransfer bool
}

func (m *FileManager) enter(ctx context.Context) (visitor, error) {
	id, err := signedin.ID(ctx)
	if err != nil {
		return visitor{}, err
	}
	if may, err := allowed(ctx, m.cfg.Access); err != nil {
		return visitor{}, err
	} else if !may {
		return visitor{}, errForbidden
	}

	entering := visitor{id: id, writable: map[string]bool{}}
	for _, volume := range m.cfg.Volumes {
		visible, err := allowed(ctx, volume.Visible)
		if err != nil {
			return visitor{}, err
		}
		if !visible {
			continue
		}
		entering.volumes = append(entering.volumes, volume)
		writable, err := allowed(ctx, volume.Writable)
		if err != nil {
			return visitor{}, err
		}
		if writable {
			entering.writable[volume.Key] = true
		}
	}
	entering.mayTransfer, err = allowed(ctx, m.cfg.Transfer)

	return entering, err
}

func (v visitor) volume(key string) (Volume, bool) {
	for _, volume := range v.volumes {
		if volume.Key == key {
			return volume, true
		}
	}

	return Volume{}, false
}

func (v visitor) volumeKeys() []string {
	keys := make([]string, 0, len(v.volumes))
	for _, volume := range v.volumes {
		keys = append(keys, volume.Key)
	}

	return keys
}

func (v visitor) canWrite(volumeKeys ...string) bool {
	for _, key := range volumeKeys {
		if !v.writable[key] {
			return false
		}
	}

	return true
}

func (v visitor) checkTransfer(items selection, target location, copying bool) error {
	if !v.canWrite(target.volume.Key) || (!copying && !v.canWrite(items.volumeKeys()...)) {
		return errForbidden
	}
	for _, key := range items.volumeKeys() {
		if key != target.volume.Key && !v.mayTransfer {
			return errForbidden
		}
	}

	return nil
}

func (m *FileManager) locate(ctx context.Context, visitor visitor, key *string, folderID *int64) (location, error) {
	if len(visitor.volumes) == 0 {
		return location{}, errNotFound
	}
	at := location{volume: visitor.volumes[0]}
	if wanted := valueOr(key, ""); wanted != "" {
		volume, ok := visitor.volume(wanted)
		if !ok {
			return location{}, errNotFound
		}
		at.volume = volume
	}
	if folderID == nil {
		return at, nil
	}

	inside, err := m.activeFolder(ctx, at.volume, folderID)
	if err != nil {
		return location{}, err
	}
	if inside == nil {
		return location{}, errNotFound
	}

	return at.inside(inside), nil
}

func (m *FileManager) selected(ctx context.Context, visitor visitor, given chosen, fromTrash bool) (selection, error) {
	folders, files := m.folders(), m.files()
	if fromTrash {
		folders, files = m.trashed(foldersTable), m.trashed(filesTable)
	}

	var items selection
	var err error
	items.folders, err = folders.WhereIn("volume", visitor.volumeKeys()).WhereIn("id", given.Folders).OrderBy("name").Get[folder](ctx)
	if err != nil {
		return items, err
	}
	items.files, err = files.WhereIn("volume", visitor.volumeKeys()).WhereIn("id", given.Files).OrderBy("name").Get[file](ctx)
	if err != nil {
		return items, err
	}
	if items.count() == 0 {
		return items, errNotFound
	}

	return items, nil
}
