package filemanager

import (
	"context"
	"path"
	"strconv"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

const (
	maxFilesPerUpload   = 50
	maxUploadPathLength = 1000
)

type uploadInput struct {
	Files    []*web.Upload `json:"files"`
	Paths    []*string     `json:"paths"`
	Volume   *string       `json:"volume"`
	FolderID *int64        `json:"folder_id"`
}

type incoming struct {
	upload *web.Upload
	name   string
	steps  []string
}

// Laravel reads the body before the handler runs, so what decides whether and how much to read has to come earlier.
type beforeUpload struct{}

func (beforeUpload) Handle(r *web.Request, next web.Next) *web.Response {
	m := From(r)
	visitor, err := m.enter(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(visitor.writable) == 0 {
		return web.Fail(errForbidden)
	}

	limits := r.Limits()
	limits.Uploads = int64(m.cfg.MaxRequestKilobytes) << 10
	limits.Files = maxFilesPerUpload
	r.SetLimits(limits)

	return next(r)
}

func (m *FileManager) storeFiles(r *web.Request, visitor visitor) (any, error) {
	var given uploadInput
	err := r.ValidateInto(&given,
		rule.Field(&given.Files, rule.Required, rule.Max(maxFilesPerUpload), rule.Each(rule.File, rule.Max(m.cfg.MaxUploadKilobytes))),
		rule.Field(&given.Volume, rule.Max(maxVolumeKeyLength)),
	)
	if err != nil {
		return nil, err
	}
	at, err := m.locate(r, visitor, given.Volume, given.FolderID)
	if err != nil {
		return nil, err
	}
	if !visitor.canWrite(at.volume.Key) {
		return nil, errForbidden
	}
	arrivals, err := checkUploads(r, given, at.volume)
	if err != nil {
		return nil, err
	}

	places := map[string]location{}
	for _, arrival := range arrivals {
		place, err := m.folderFor(r, at, arrival.steps, places, visitor.id)
		if err != nil {
			return nil, err
		}
		if err := m.storeUpload(r, arrival, place, visitor.id); err != nil {
			return nil, err
		}
	}

	return map[string]int{"uploaded": len(arrivals)}, nil
}

func checkUploads(ctx context.Context, given uploadInput, volume Volume) ([]incoming, error) {
	arrivals := make([]incoming, 0, len(given.Files))
	for i, upload := range given.Files {
		field := "files." + strconv.Itoa(i)
		if upload == nil {
			return nil, &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{"The file is missing."}}}}
		}
		name, err := cleanName(ctx, field, upload.Name, volume)
		if err != nil {
			return nil, err
		}

		arrival := incoming{upload: upload, name: name}
		if i < len(given.Paths) {
			relative := valueOr(given.Paths[i], "")
			if utf8.RuneCountInString(relative) > maxUploadPathLength {
				return nil, invalid.Field(ctx, "paths."+strconv.Itoa(i), "This path is too long.")
			}
			for _, step := range folderSteps(relative) {
				step, err := cleanName(ctx, "paths."+strconv.Itoa(i), step, volume)
				if err != nil {
					return nil, err
				}
				arrival.steps = append(arrival.steps, step)
			}
		}
		arrivals = append(arrivals, arrival)
	}

	return arrivals, nil
}

func (m *FileManager) folderFor(ctx context.Context, at location, steps []string, places map[string]location, userID int64) (location, error) {
	key := ""
	for _, name := range steps {
		key += "/" + name
		if known, ok := places[key]; ok {
			at = known

			continue
		}
		next, err := firstOrNil[folder](ctx, m.foldersAt(at).WhereEq("name", name))
		if err != nil {
			return at, err
		}
		if next == nil {
			if next, err = m.createFolder(ctx, at, name, userID); err != nil {
				return at, err
			}
		}
		at = at.inside(next)
		places[key] = at
	}

	return at, nil
}

func (m *FileManager) storeUpload(ctx context.Context, arrival incoming, at location, userID int64) error {
	contentType := mimeType(arrival.upload.ContentType())
	id, err := m.insert(ctx, filesTable, db.Values{
		"volume":         at.volume.Key,
		"folder_id":      at.folderID(),
		"name":           arrival.name,
		"mime_type":      contentType,
		"size":           arrival.upload.Size,
		"uploaded_by_id": userID,
	})
	if err != nil {
		return err
	}
	stored := file{ID: id, Volume: at.volume.Key, Name: arrival.name, MimeType: contentType}
	if err := m.keepUpload(ctx, stored, arrival, at); err != nil {
		if _, undo := m.table(filesTable).WhereEq("id", id).Delete(context.WithoutCancel(ctx)); undo != nil {
			return undo
		}

		return err
	}
	if err := m.addPreview(ctx, stored, at.volume, arrival.upload.Path()); err != nil {
		return err
	}
	if !m.cfg.ExtractText {
		return nil
	}

	text := m.extractText(ctx, stored, arrival.upload.Path(), false)
	if err := m.storeText(ctx, id, at.volume, text); err != nil {
		return err
	}
	if !m.cfg.OCR || !(stored.isPDF() || stored.isImage()) || utf8.RuneCountInString(text) >= minTextWithoutRecognition {
		return nil
	}
	_, err = queue.Dispatch(ctx, ExtractFileText{FileID: id})

	return err
}

func (m *FileManager) keepUpload(ctx context.Context, stored file, arrival incoming, at location) error {
	target, err := m.pathForNewFile(ctx, stored.ID, at, arrival.name)
	if err != nil {
		return err
	}
	content, err := arrival.upload.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	if err := at.volume.disk().WriteStream(ctx, target, content); err != nil {
		return err
	}

	values := db.Values{"path": target}
	if at.volume.Direct {
		values["name"] = path.Base(target)
	}
	if err := m.update(ctx, filesTable, stored.ID, values); err != nil {
		return err
	}

	return m.refreshFingerprint(ctx, at.volume, stored.ID, target)
}
