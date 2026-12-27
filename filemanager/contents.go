package filemanager

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/lang"
	"go.laravel.com/urls"
)

// PHP's ISO 8601 format, which writes UTC as +00:00 rather than Z.
const timeFormat = "2006-01-02T15:04:05-07:00"

// ----- Shapes -----

type step struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type folderEntry struct {
	Type        string  `json:"type"`
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	ItemCount   int     `json:"itemCount"`
	Owner       *string `json:"owner"`
	OwnerAvatar *string `json:"ownerAvatar"`
	CreatedAt   *string `json:"createdAt"`
	UpdatedAt   *string `json:"updatedAt"`
}

type fileEntry struct {
	Type         string  `json:"type"`
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Extension    string  `json:"extension"`
	MimeType     string  `json:"mimeType"`
	Size         int64   `json:"size"`
	IsImage      bool    `json:"isImage"`
	Width        *int    `json:"width"`
	Height       *int    `json:"height"`
	TakenAt      *string `json:"takenAt"`
	Camera       *string `json:"camera"`
	IsPDF        bool    `json:"isPdf"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	URL          string  `json:"url"`
	DownloadURL  string  `json:"downloadUrl"`
	CommentCount int     `json:"commentCount"`
	Owner        *string `json:"owner"`
	OwnerAvatar  *string `json:"ownerAvatar"`
	CreatedAt    *string `json:"createdAt"`
	UpdatedAt    *string `json:"updatedAt"`
}

type commentEntry struct {
	ID           int64   `json:"id"`
	Body         string  `json:"body"`
	Author       string  `json:"author"`
	AuthorAvatar *string `json:"authorAvatar"`
	CreatedAt    *string `json:"createdAt"`
	CanDelete    bool    `json:"canDelete"`
}

type fileDetail struct {
	fileEntry

	Notes      *string        `json:"notes"`
	FolderID   *int64         `json:"folderId"`
	UploadedBy *string        `json:"uploadedBy"`
	Comments   []commentEntry `json:"comments"`
}

type trashEntry struct {
	Type            string   `json:"type"`
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Extension       *string  `json:"extension"`
	Size            *int64   `json:"size"`
	OriginalPath    []string `json:"originalPath"`
	DeletedAt       *string  `json:"deletedAt"`
	DeletedBy       *string  `json:"deletedBy"`
	DeletedByAvatar *string  `json:"deletedByAvatar"`
}

type Contents struct {
	Volume   string        `json:"volume"`
	CanWrite bool          `json:"canWrite"`
	FolderID *int64        `json:"folderId"`
	Path     []step        `json:"path"`
	Folders  []folderEntry `json:"folders"`
	Files    []fileEntry   `json:"files"`
	View     View          `json:"view"`
}

type VolumeTree struct {
	Key        string       `json:"key"`
	Name       string       `json:"name"`
	CanWrite   bool         `json:"canWrite"`
	TrashCount int          `json:"trashCount"`
	Folders    []treeFolder `json:"folders"`
}

// ----- Reading a folder -----

func (m *FileManager) contents(ctx context.Context, visitor visitor, at location) (Contents, error) {
	answer := Contents{Volume: at.volume.Key, CanWrite: visitor.canWrite(at.volume.Key), FolderID: at.folderID(), Path: []step{}}
	chain, err := m.ancestry(ctx, at.folder)
	if err != nil {
		return answer, err
	}
	for _, above := range chain {
		answer.Path = append(answer.Path, step{ID: above.ID, Name: above.Name})
	}

	folders, err := m.foldersAt(at).OrderBy("name").Get[folder](ctx)
	if err != nil {
		return answer, err
	}
	if answer.Folders, err = m.folderEntries(ctx, folders); err != nil {
		return answer, err
	}
	files, err := m.filesAt(at).OrderBy("name").Get[file](ctx)
	if err != nil {
		return answer, err
	}
	if answer.Files, err = m.fileEntries(ctx, files); err != nil {
		return answer, err
	}
	answer.View, err = m.view(ctx, visitor.id, at)

	return answer, err
}

func (m *FileManager) trees(ctx context.Context, visitor visitor) ([]VolumeTree, error) {
	trees := make([]VolumeTree, 0, len(visitor.volumes))
	for _, volume := range visitor.volumes {
		folders, err := m.flattened(ctx, volume)
		if err != nil {
			return nil, err
		}
		tree := VolumeTree{Key: volume.Key, Name: lang.Get(ctx, volume.Name), CanWrite: visitor.canWrite(volume.Key), Folders: folders}
		if tree.CanWrite {
			if tree.TrashCount, err = m.trashCount(ctx, volume); err != nil {
				return nil, err
			}
		}
		trees = append(trees, tree)
	}

	return trees, nil
}

// ----- Presenting -----

func (m *FileManager) folderEntries(ctx context.Context, folders []folder) ([]folderEntry, error) {
	ids, owners := make([]int64, 0, len(folders)), make([]*int64, 0, len(folders))
	for _, item := range folders {
		ids = append(ids, item.ID)
		owners = append(owners, item.CreatedByID)
	}
	people, err := m.lookUp(ctx, owners)
	if err != nil {
		return nil, err
	}
	children, err := countBy(ctx, m.folders(), "parent_id", ids)
	if err != nil {
		return nil, err
	}
	files, err := countBy(ctx, m.files(), "folder_id", ids)
	if err != nil {
		return nil, err
	}

	entries := make([]folderEntry, 0, len(folders))
	for _, item := range folders {
		owner, avatar := people.of(item.CreatedByID)
		entries = append(entries, folderEntry{
			Type:        "folder",
			ID:          item.ID,
			Name:        item.Name,
			ItemCount:   children[item.ID] + files[item.ID],
			Owner:       owner,
			OwnerAvatar: avatar,
			CreatedAt:   formatTime(item.CreatedAt),
			UpdatedAt:   formatTime(item.UpdatedAt),
		})
	}

	return entries, nil
}

func (m *FileManager) folderEntry(ctx context.Context, id int64) (folderEntry, error) {
	folders, err := m.folders().WhereEq("id", id).Get[folder](ctx)
	if err != nil {
		return folderEntry{}, err
	}
	entries, err := m.folderEntries(ctx, folders)
	if err != nil || len(entries) == 0 {
		return folderEntry{}, err
	}

	return entries[0], nil
}

func (m *FileManager) fileEntries(ctx context.Context, files []file) ([]fileEntry, error) {
	ids, owners := make([]int64, 0, len(files)), make([]*int64, 0, len(files))
	for _, item := range files {
		ids = append(ids, item.ID)
		owners = append(owners, item.UploadedByID)
	}
	people, err := m.lookUp(ctx, owners)
	if err != nil {
		return nil, err
	}
	comments, err := countBy(ctx, m.table(commentsTable), "file_id", ids)
	if err != nil {
		return nil, err
	}

	entries := make([]fileEntry, 0, len(files))
	for _, item := range files {
		content, err := m.url(ctx, routeFileContent, "file", item.ID)
		if err != nil {
			return nil, err
		}
		thumbnail, err := m.thumbnailURL(ctx, item)
		if err != nil {
			return nil, err
		}
		owner, avatar := people.of(item.UploadedByID)
		entries = append(entries, fileEntry{
			Type:         "file",
			ID:           item.ID,
			Name:         item.Name,
			Extension:    strings.ToUpper(item.extension()),
			MimeType:     item.MimeType,
			Size:         item.Size,
			IsImage:      item.isImage(),
			Width:        item.Width,
			Height:       item.Height,
			TakenAt:      item.TakenAt,
			Camera:       item.Camera,
			IsPDF:        item.isPDF(),
			ThumbnailURL: thumbnail,
			URL:          content,
			DownloadURL:  content + "?download=1",
			CommentCount: comments[item.ID],
			Owner:        owner,
			OwnerAvatar:  avatar,
			CreatedAt:    formatTime(item.CreatedAt),
			UpdatedAt:    formatTime(item.UpdatedAt),
		})
	}

	return entries, nil
}

func (m *FileManager) thumbnailURL(ctx context.Context, item file) (*string, error) {
	if item.ThumbnailPath == nil {
		return nil, nil
	}
	link, err := m.url(ctx, routeFileThumbnail, "file", item.ID)
	if err != nil {
		return nil, err
	}
	if item.UpdatedAt != nil {
		link += "?v=" + strconv.FormatInt(item.UpdatedAt.Unix(), 10)
	}

	return &link, nil
}

func (m *FileManager) detail(ctx context.Context, visitor visitor, id int64) (fileDetail, error) {
	stored, err := m.reloadFile(ctx, id)
	if err != nil {
		return fileDetail{}, err
	}
	if stored == nil {
		return fileDetail{}, errNotFound
	}
	entries, err := m.fileEntries(ctx, []file{*stored})
	if err != nil {
		return fileDetail{}, err
	}
	comments, err := m.commentEntries(ctx, visitor, id)

	return fileDetail{
		fileEntry:  entries[0],
		Notes:      stored.Notes,
		FolderID:   stored.FolderID,
		UploadedBy: entries[0].Owner,
		Comments:   comments,
	}, err
}

func (m *FileManager) commentEntries(ctx context.Context, visitor visitor, fileID int64) ([]commentEntry, error) {
	comments, err := m.table(commentsTable).WhereEq("file_id", fileID).OrderBy("id").Get[comment](ctx)
	if err != nil {
		return nil, err
	}
	authors := make([]*int64, 0, len(comments))
	for _, item := range comments {
		authors = append(authors, item.UserID)
	}
	people, err := m.lookUp(ctx, authors)
	if err != nil {
		return nil, err
	}

	entries := make([]commentEntry, 0, len(comments))
	for _, item := range comments {
		author, avatar := people.of(item.UserID)
		entries = append(entries, commentEntry{
			ID:           item.ID,
			Body:         item.Body,
			Author:       valueOr(author, lang.Get(ctx, "Deleted user")),
			AuthorAvatar: avatar,
			CreatedAt:    formatTime(item.CreatedAt),
			CanDelete:    valueOr(item.UserID, 0) == visitor.id,
		})
	}

	return entries, nil
}

// ----- People, counts and links -----

type directory map[int64]Person

func (m *FileManager) lookUp(ctx context.Context, given []*int64) (directory, error) {
	seen := map[int64]bool{}
	var ids []int64
	for _, id := range given {
		if id != nil && !seen[*id] {
			seen[*id] = true
			ids = append(ids, *id)
		}
	}

	return m.people(ctx, ids)
}

func (d directory) of(id *int64) (name, avatar *string) {
	person, ok := d[valueOr(id, 0)]
	if !ok {
		return nil, nil
	}
	if person.Avatar != "" {
		avatar = &person.Avatar
	}

	return &person.Name, avatar
}

func countBy(ctx context.Context, query *db.Query, column string, ids []int64) (map[int64]int, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	counted, err := query.SelectRaw(column+" as id, count(*) as total").WhereIn(column, ids).GroupBy(column).Get[struct {
		ID    int64
		Total int
	}](ctx)
	if err != nil {
		return nil, err
	}

	totals := make(map[int64]int, len(counted))
	for _, group := range counted {
		totals[group.ID] = group.Total
	}

	return totals, nil
}

func (m *FileManager) url(ctx context.Context, name string, params ...any) (string, error) {
	return urls.Route(ctx, m.cfg.RouteNamePrefix+name, params...)
}

func formatTime(moment *time.Time) *string {
	if moment == nil {
		return nil
	}

	return new(moment.Format(timeFormat))
}
