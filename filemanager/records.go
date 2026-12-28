package filemanager

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"maps"
	"path"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
)

const (
	foldersTable      = "folders"
	filesTable        = "files"
	commentsTable     = "comments"
	contentsTable     = "file_contents"
	viewSettingsTable = "view_settings"
	preferencesTable  = "preferences"
)

type folder struct {
	ID          int64
	Volume      string
	ParentID    *int64
	Name        string
	DiskPath    *string
	CreatedByID *int64
	DeletedAt   *time.Time
	TrashRoot   bool
	DeletedByID *int64
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
}

type file struct {
	ID            int64
	Volume        string
	FolderID      *int64
	Name          string
	Path          *string
	ThumbnailPath *string
	MimeType      string
	Size          int64
	Width         *int
	Height        *int
	TakenAt       *string
	Camera        *string
	Fingerprint   *string
	Notes         *string
	UploadedByID  *int64
	DeletedAt     *time.Time
	TrashRoot     bool
	DeletedByID   *int64
	CreatedAt     *time.Time
	UpdatedAt     *time.Time
}

type comment struct {
	ID        int64
	FileID    int64
	UserID    *int64
	Body      string
	CreatedAt *time.Time
	UpdatedAt *time.Time
}

func (f file) isImage() bool {
	return strings.HasPrefix(f.MimeType, "image/")
}

func (f file) isHEIC() bool {
	return strings.HasPrefix(f.MimeType, "image/heic") || strings.HasPrefix(f.MimeType, "image/heif")
}

func (f file) isPDF() bool {
	return f.MimeType == "application/pdf"
}

func (f file) extension() string {
	return strings.TrimPrefix(path.Ext(f.Name), ".")
}

// ----- Queries -----

func (m *FileManager) table(name string) *db.Query {
	return db.Table(m.cfg.Tables.name(name))
}

func (m *FileManager) folders() *db.Query {
	return m.table(foldersTable).WhereNull("deleted_at")
}

func (m *FileManager) files() *db.Query {
	return m.table(filesTable).WhereNull("deleted_at")
}

func whereNullable(query *db.Query, column string, value *int64) *db.Query {
	if value == nil {
		return query.WhereNull(column)
	}

	return query.WhereEq(column, *value)
}

func (m *FileManager) foldersAt(at location) *db.Query {
	return whereNullable(m.folders().WhereEq("volume", at.volume.Key), "parent_id", at.folderID())
}

func (m *FileManager) filesAt(at location) *db.Query {
	return whereNullable(m.files().WhereEq("volume", at.volume.Key), "folder_id", at.folderID())
}

func firstOrNil[T any](ctx context.Context, query *db.Query) (*T, error) {
	found, err := query.Limit(1).Get[T](ctx)
	if err != nil || len(found) == 0 {
		return nil, err
	}

	return &found[0], nil
}

// ----- Writing -----

func (m *FileManager) insert(ctx context.Context, table string, values db.Values) (int64, error) {
	now := date.Now(ctx)
	row := db.Values{"created_at": now, "updated_at": now}
	maps.Copy(row, values)

	return m.table(table).InsertGetID(ctx, row)
}

func (m *FileManager) update(ctx context.Context, table string, id int64, values db.Values) error {
	row := maps.Clone(values)
	row["updated_at"] = date.Now(ctx)
	_, err := m.table(table).WhereEq("id", id).Update(ctx, row)

	return err
}

func (m *FileManager) createFolderRecord(ctx context.Context, values db.Values) (*folder, error) {
	id, err := m.insert(ctx, foldersTable, values)
	if err != nil {
		return nil, err
	}

	return firstOrNil[folder](ctx, m.table(foldersTable).WhereEq("id", id))
}

func (m *FileManager) reloadFile(ctx context.Context, id int64) (*file, error) {
	return firstOrNil[file](ctx, m.table(filesTable).WhereEq("id", id))
}

// ----- Storage paths -----

func (m *FileManager) mediaHash(fileID int64) string {
	sum := md5.Sum([]byte(m.cfg.HashSalt + strconv.FormatInt(fileID, 10)))

	return hex.EncodeToString(sum[:])
}

func (m *FileManager) mediaPath(fileID int64, name string) string {
	hash := m.mediaHash(fileID)

	return path.Join(m.environment, m.cfg.Tables.name(filesTable), hash[:2], hash[2:4], hash[4:6], hash[6:], "original."+storedExtension(name))
}

func storedExtension(name string) string {
	extension := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if extension == "" || len(extension) > 16 || strings.Trim(extension, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		return "bin"
	}

	return extension
}
