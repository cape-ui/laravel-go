package filemanager

import (
	"context"
	"mime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/invalid"
)

const (
	maxQueryLength   = 255
	maxNotesLength   = 20_000
	maxCommentLength = 5_000

	unlimited = time.Duration(0)
)

const (
	routeContents         = "filemanager.contents"
	routeSearch           = "filemanager.search"
	routeView             = "filemanager.view"
	routePreferences      = "filemanager.preferences"
	routeFolders          = "filemanager.folders.index"
	routeFolderStore      = "filemanager.folders.store"
	routeFolderWithItems  = "filemanager.folders.store-with-items"
	routeFolderRename     = "filemanager.folders.rename"
	routeItemsMove        = "filemanager.items.move"
	routeItemsCopy        = "filemanager.items.copy"
	routeItemsEstimate    = "filemanager.items.estimate"
	routeItemsDestroy     = "filemanager.items.destroy"
	routeItemsZip         = "filemanager.items.zip"
	routeTrash            = "filemanager.trash.index"
	routeTrashRestore     = "filemanager.trash.restore"
	routeTrashPurge       = "filemanager.trash.purge"
	routeTrashEmpty       = "filemanager.trash.empty"
	routeFileStore        = "filemanager.files.store"
	routeFileShow         = "filemanager.files.show"
	routeFileUpdate       = "filemanager.files.update"
	routeFileContent      = "filemanager.files.content"
	routeFileThumbnail    = "filemanager.files.thumbnail"
	routeCommentStore     = "filemanager.comments.store"
	routeCommentDestroy   = "filemanager.comments.destroy"
	contentCacheControl   = "private, max-age=3600"
	thumbnailCacheControl = "private, max-age=604800"
)

func Routes(route *routing.Router) {
	slow := route.Timeout(unlimited)

	route.Get("/contents", data((*FileManager).showContents)).Name(routeContents)
	route.Get("/search", data((*FileManager).search)).Name(routeSearch)
	route.Put("/view", data((*FileManager).putView)).Name(routeView)
	route.Put("/preferences", data((*FileManager).putPreferences)).Name(routePreferences)

	route.Get("/folders", data((*FileManager).showFolders)).Name(routeFolders)
	route.Post("/folders", data((*FileManager).storeFolder)).Name(routeFolderStore)
	slow.Post("/folders/with-items", data((*FileManager).storeFolderWithItems)).Name(routeFolderWithItems)
	slow.Put("/folders/{folder}", data((*FileManager).putFolder)).Name(routeFolderRename)

	slow.Put("/items/move", data((*FileManager).move)).Name(routeItemsMove)
	slow.Post("/items/copy", data((*FileManager).copy)).Name(routeItemsCopy)
	slow.Post("/items/estimate", data((*FileManager).showEstimate)).Name(routeItemsEstimate)
	route.Delete("/items", data((*FileManager).destroyItems)).Name(routeItemsDestroy)
	slow.Get("/items/zip", respond((*FileManager).downloadZip)).Name(routeItemsZip)

	route.Get("/trash", data((*FileManager).showTrash)).Name(routeTrash)
	slow.Post("/trash/restore", data((*FileManager).restoreItems)).Name(routeTrashRestore)
	slow.Delete("/trash/items", data((*FileManager).purgeItems)).Name(routeTrashPurge)
	slow.Delete("/trash", data((*FileManager).emptyTrash)).Name(routeTrashEmpty)

	slow.Middleware(beforeUpload{}).Post("/files", data((*FileManager).storeFiles)).Name(routeFileStore)
	route.Get("/files/{file}", data((*FileManager).showFile)).Name(routeFileShow)
	slow.Put("/files/{file}", data((*FileManager).putFile)).Name(routeFileUpdate)
	slow.Get("/files/{file}/content", respond((*FileManager).showContent)).Name(routeFileContent)
	route.Get("/files/{file}/thumbnail", respond((*FileManager).showThumbnail)).Name(routeFileThumbnail)
	route.Post("/files/{file}/comments", data((*FileManager).storeComment)).Name(routeCommentStore)
	route.Delete("/comments/{comment}", data((*FileManager).destroyComment)).Name(routeCommentDestroy)
}

func respond(answer func(m *FileManager, r *web.Request, visitor visitor) (*web.Response, error)) web.Handler {
	return func(r *web.Request) *web.Response {
		m := From(r)
		visitor, err := m.enter(r)
		if err != nil {
			return web.Fail(err)
		}
		response, err := answer(m, r, visitor)
		if err != nil {
			return web.Fail(err)
		}

		return response
	}
}

func data(answer func(m *FileManager, r *web.Request, visitor visitor) (any, error)) web.Handler {
	return respond(func(m *FileManager, r *web.Request, visitor visitor) (*web.Response, error) {
		content, err := answer(m, r, visitor)
		if err != nil {
			return nil, err
		}

		return web.JSON(map[string]any{"data": content}), nil
	})
}

// A browser that closes the page must not leave a move or copy half done.
func completely(r *web.Request, work func(ctx context.Context) error) error {
	return db.Transaction(context.WithoutCancel(r), work)
}

// ----- Browsing -----

func (m *FileManager) showContents(r *web.Request, visitor visitor) (any, error) {
	at, err := m.locationInQuery(r, visitor)
	if err != nil {
		return nil, err
	}
	if err := m.scanFolder(r, at); err != nil {
		return nil, err
	}

	return m.contents(r, visitor, at)
}

func (m *FileManager) search(r *web.Request, visitor visitor) (any, error) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		return nil, invalid.Field(r, "q", "The :attribute field is required.", "attribute", "q")
	}
	if utf8.RuneCountInString(query) > maxQueryLength {
		return nil, invalid.Field(r, "q", "The :attribute field must not be greater than :max characters.", "attribute", "q", "max", maxQueryLength)
	}
	within, err := m.locationInQuery(r, visitor)
	if err != nil {
		return nil, err
	}

	return m.find(r, within, query)
}

func (m *FileManager) showFolders(r *web.Request, visitor visitor) (any, error) {
	trees, err := m.trees(r, visitor)

	return map[string]any{"volumes": trees}, err
}

type viewInput struct {
	Volume        *string `json:"volume"`
	FolderID      *int64  `json:"folder_id"`
	Mode          string  `json:"mode"`
	TileSize      int     `json:"tile_size"`
	SortBy        string  `json:"sort_by"`
	SortDirection string  `json:"sort_direction"`
}

func (i *viewInput) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Volume, rule.Max(maxVolumeKeyLength)),
		rule.Field(&i.Mode, rule.Required, rule.In(viewModes...)),
		rule.Field(&i.TileSize, rule.Required, rule.Between(minTile, maxTile)),
		rule.Field(&i.SortBy, rule.Required, rule.In(viewSorts...)),
		rule.Field(&i.SortDirection, rule.Required, rule.In(viewDirections...)),
	)
}

func (m *FileManager) putView(r *web.Request, visitor visitor) (any, error) {
	given, err := r.Validate[viewInput]()
	if err != nil {
		return nil, err
	}
	at, err := m.locate(r, visitor, given.Volume, given.FolderID)
	if err != nil {
		return nil, err
	}

	return saved, m.saveView(r, visitor.id, at, View{Mode: given.Mode, TileSize: given.TileSize, SortBy: given.SortBy, SortDirection: given.SortDirection})
}

var saved = map[string]bool{"saved": true}

type preferencesInput struct {
	InfoWidth validation.Sometimes[int]         `json:"info_width"`
	TreeWidth validation.Sometimes[int]         `json:"tree_width"`
	InfoOpen  validation.Sometimes[bool]        `json:"info_open"`
	Tabs      validation.Sometimes[[]storedTab] `json:"tabs"`
	ActiveTab validation.Sometimes[int]         `json:"active_tab"`
}

func (i *preferencesInput) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.InfoWidth, rule.Between(infoWidths.Min, infoWidths.Max)),
		rule.Field(&i.TreeWidth, rule.Between(treeWidths.Min, treeWidths.Max)),
		rule.Field(&i.Tabs, rule.Required, rule.Max(maxTabs)),
		rule.Field(&i.ActiveTab, rule.Between(0, maxTabs)),
	)
}

func (m *FileManager) putPreferences(r *web.Request, visitor visitor) (any, error) {
	given, err := r.Validate[preferencesInput]()
	if err != nil {
		return nil, err
	}

	values := db.Values{}
	if given.InfoWidth.Present {
		values["info_width"] = given.InfoWidth.Value
	}
	if given.TreeWidth.Present {
		values["tree_width"] = given.TreeWidth.Value
	}
	if given.InfoOpen.Present {
		values["info_open"] = given.InfoOpen.Value
	}
	if given.Tabs.Present {
		if !given.ActiveTab.Present {
			return nil, invalid.Field(r, "active_tab", "The :attribute field is required.", "attribute", "active tab")
		}
		for i, tab := range given.Tabs.Value {
			if tab.Volume == "" || len(tab.Volume) > maxVolumeKeyLength {
				return nil, invalid.Field(r, "tabs."+strconv.Itoa(i)+".volume", "The :attribute field is required.", "attribute", "volume")
			}
		}
		values["tabs"] = db.NewJSON(given.Tabs.Value)
		values["active_tab"] = given.ActiveTab.Value
	}
	if len(values) == 0 {
		return saved, nil
	}

	return saved, m.savePreferences(r, visitor.id, values)
}

// ----- Folders -----

type folderInput struct {
	Volume   *string `json:"volume"`
	ParentID *int64  `json:"parent_id"`
	Name     *string `json:"name"`
}

func (m *FileManager) storeFolder(r *web.Request, visitor visitor) (any, error) {
	given, err := r.Bind[folderInput]()
	if err != nil {
		return nil, err
	}
	at, err := m.locate(r, visitor, given.Volume, given.ParentID)
	if err != nil {
		return nil, err
	}
	if !visitor.canWrite(at.volume.Key) {
		return nil, errForbidden
	}

	made, err := m.newFolder(r, strings.TrimSpace(valueOr(given.Name, "")), at, visitor.id, "New folder")
	if err != nil {
		return nil, err
	}

	return m.folderAnswer(r, made.ID)
}

type chosen struct {
	Folders []int64 `json:"folders"`
	Files   []int64 `json:"files"`
}

type folderWithItemsInput struct {
	Folders  []int64 `json:"folders"`
	Files    []int64 `json:"files"`
	Volume   *string `json:"volume"`
	ParentID *int64  `json:"parent_id"`
}

func (m *FileManager) storeFolderWithItems(r *web.Request, visitor visitor) (any, error) {
	given, err := r.Bind[folderWithItemsInput]()
	if err != nil {
		return nil, err
	}
	items, err := m.selected(r, visitor, chosen{Folders: given.Folders, Files: given.Files}, false)
	if err != nil {
		return nil, err
	}
	at, err := m.locate(r, visitor, given.Volume, given.ParentID)
	if err != nil {
		return nil, err
	}
	if err := visitor.checkTransfer(items, at, false); err != nil {
		return nil, err
	}

	var made *folder
	err = completely(r, func(ctx context.Context) error {
		if made, err = m.newFolder(ctx, "", at, visitor.id, "New folder with items"); err != nil {
			return err
		}

		return m.moveItems(ctx, items, at.inside(made))
	})
	if err != nil {
		return nil, err
	}

	return m.folderAnswer(r, made.ID)
}

type nameInput struct {
	Name string `json:"name"`
}

func (i *nameInput) Rules() validation.Rules {
	return validation.For(i, rule.Field(&i.Name, rule.Required, rule.Max(maxNameLength)))
}

func (m *FileManager) putFolder(r *web.Request, visitor visitor) (any, error) {
	id, err := r.PathInt("folder")
	if err != nil {
		return nil, err
	}
	renaming, err := firstOrNil[folder](r, m.folders().WhereEq("id", id))
	if err != nil {
		return nil, err
	}
	if renaming == nil {
		return nil, errNotFound
	}
	if !visitor.canWrite(renaming.Volume) {
		return nil, errForbidden
	}
	given, err := r.Validate[nameInput]()
	if err != nil {
		return nil, err
	}
	err = completely(r, func(ctx context.Context) error { return m.renameFolder(ctx, *renaming, given.Name) })
	if err != nil {
		return nil, err
	}

	return m.folderAnswer(r, id)
}

func (m *FileManager) folderAnswer(ctx context.Context, id int64) (any, error) {
	entry, err := m.folderEntry(ctx, id)

	return map[string]any{"folder": entry}, err
}

// ----- Several items -----

type targetInput struct {
	Folders      []int64 `json:"folders"`
	Files        []int64 `json:"files"`
	TargetVolume *string `json:"target_volume"`
	TargetID     *int64  `json:"target_id"`
	Action       string  `json:"action"`
}

func (i targetInput) chosen() chosen {
	return chosen{Folders: i.Folders, Files: i.Files}
}

type origin struct {
	Type     string `json:"type"`
	ID       int64  `json:"id"`
	Volume   string `json:"volume"`
	FolderID *int64 `json:"folderId"`
}

func (m *FileManager) transfer(r *web.Request, visitor visitor, copying bool) (selection, location, error) {
	given, err := r.Bind[targetInput]()
	if err != nil {
		return selection{}, location{}, err
	}
	items, err := m.selected(r, visitor, given.chosen(), false)
	if err != nil {
		return items, location{}, err
	}
	target, err := m.locate(r, visitor, given.TargetVolume, given.TargetID)
	if err != nil {
		return items, target, err
	}

	return items, target, visitor.checkTransfer(items, target, copying)
}

func (m *FileManager) move(r *web.Request, visitor visitor) (any, error) {
	items, target, err := m.transfer(r, visitor, false)
	if err != nil {
		return nil, err
	}
	origins := make([]origin, 0, items.count())
	for _, item := range items.folders {
		origins = append(origins, origin{Type: "folder", ID: item.ID, Volume: item.Volume, FolderID: item.ParentID})
	}
	for _, item := range items.files {
		origins = append(origins, origin{Type: "file", ID: item.ID, Volume: item.Volume, FolderID: item.FolderID})
	}
	err = completely(r, func(ctx context.Context) error { return m.moveItems(ctx, items, target) })
	if err != nil {
		return nil, err
	}

	return map[string]any{"moved": items.count(), "origins": origins}, nil
}

func (m *FileManager) copy(r *web.Request, visitor visitor) (any, error) {
	items, target, err := m.transfer(r, visitor, true)
	if err != nil {
		return nil, err
	}
	var made copies
	err = completely(r, func(ctx context.Context) error {
		made, err = m.copyItems(ctx, items, target, visitor.id)

		return err
	})
	if err != nil {
		return nil, err
	}

	return map[string]any{"copied": items.count(), "copies": made}, nil
}

func (m *FileManager) showEstimate(r *web.Request, visitor visitor) (any, error) {
	given, err := r.Bind[targetInput]()
	if err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"move", "copy", "rename"}, given.Action) {
		return nil, invalid.Field(r, "action", "The selected :attribute is invalid.", "attribute", "action")
	}
	items, err := m.selected(r, visitor, given.chosen(), false)
	if err != nil {
		return nil, err
	}
	var target location
	if given.Action != "rename" {
		if target, err = m.locate(r, visitor, given.TargetVolume, given.TargetID); err != nil {
			return nil, err
		}
	}

	return m.estimate(r, given.Action, items, target)
}

func (m *FileManager) destroyItems(r *web.Request, visitor visitor) (any, error) {
	items, err := m.writableItems(r, visitor, false)
	if err != nil {
		return nil, err
	}
	err = completely(r, func(ctx context.Context) error { return m.trashItems(ctx, items, visitor.id) })

	return map[string]int{"trashed": items.count()}, err
}

func (m *FileManager) writableItems(r *web.Request, visitor visitor, fromTrash bool) (selection, error) {
	given, err := r.Bind[chosen]()
	if err != nil {
		return selection{}, err
	}
	items, err := m.selected(r, visitor, given, fromTrash)
	if err != nil {
		return items, err
	}
	if !visitor.canWrite(items.volumeKeys()...) {
		return items, errForbidden
	}

	return items, nil
}

func (m *FileManager) downloadZip(r *web.Request, visitor visitor) (*web.Response, error) {
	folders, err := numbersInQuery(r, "folders")
	if err != nil {
		return nil, err
	}
	files, err := numbersInQuery(r, "files")
	if err != nil {
		return nil, err
	}
	items, err := m.selected(r, visitor, chosen{Folders: folders, Files: files}, false)
	if err != nil {
		return nil, err
	}

	return m.zip(r, items)
}

// ----- Trash -----

func (m *FileManager) writableLocation(r *web.Request, visitor visitor) (location, error) {
	at, err := m.locationInQuery(r, visitor)
	if err == nil && !visitor.canWrite(at.volume.Key) {
		err = errForbidden
	}

	return at, err
}

func (m *FileManager) showTrash(r *web.Request, visitor visitor) (any, error) {
	at, err := m.writableLocation(r, visitor)
	if err != nil {
		return nil, err
	}
	entries, err := m.trashEntries(r, at.volume)
	if err != nil {
		return nil, err
	}
	var retentionDays *int
	if m.cfg.TrashDays > 0 {
		retentionDays = &m.cfg.TrashDays
	}

	return map[string]any{"entries": entries, "retentionDays": retentionDays}, nil
}

func (m *FileManager) restoreItems(r *web.Request, visitor visitor) (any, error) {
	items, err := m.writableItems(r, visitor, true)
	if err != nil {
		return nil, err
	}
	err = completely(r, func(ctx context.Context) error { return m.restore(ctx, items) })

	return map[string]int{"restored": items.count()}, err
}

func (m *FileManager) purgeItems(r *web.Request, visitor visitor) (any, error) {
	items, err := m.writableItems(r, visitor, true)
	if err != nil {
		return nil, err
	}
	err = completely(r, func(ctx context.Context) error { return m.purge(ctx, items) })

	return map[string]int{"deleted": items.count()}, err
}

func (m *FileManager) emptyTrash(r *web.Request, visitor visitor) (any, error) {
	at, err := m.writableLocation(r, visitor)
	if err != nil {
		return nil, err
	}
	items, err := m.trashOf(r, at.volume)
	if err != nil {
		return nil, err
	}
	err = completely(r, func(ctx context.Context) error { return m.purge(ctx, items) })

	return map[string]int{"deleted": items.count()}, err
}

// ----- Files -----

func (m *FileManager) fileInPath(r *web.Request) (file, error) {
	id, err := r.PathInt("file")
	if err != nil {
		return file{}, err
	}
	stored, err := firstOrNil[file](r, m.files().WhereEq("id", id))
	if err != nil {
		return file{}, err
	}
	if stored == nil {
		return file{}, errNotFound
	}

	return *stored, nil
}

func (m *FileManager) visibleFile(r *web.Request, visitor visitor) (file, Volume, error) {
	stored, err := m.fileInPath(r)
	if err != nil {
		return stored, Volume{}, err
	}
	volume, ok := visitor.volume(stored.Volume)
	if !ok {
		return stored, volume, errForbidden
	}

	return stored, volume, nil
}

func (m *FileManager) writableFile(r *web.Request, visitor visitor) (file, Volume, error) {
	stored, volume, err := m.visibleFile(r, visitor)
	if err == nil && !visitor.canWrite(volume.Key) {
		err = errForbidden
	}

	return stored, volume, err
}

func (m *FileManager) fileAnswer(ctx context.Context, visitor visitor, id int64) (any, error) {
	detail, err := m.detail(ctx, visitor, id)

	return map[string]any{"file": detail}, err
}

func (m *FileManager) showFile(r *web.Request, visitor visitor) (any, error) {
	stored, _, err := m.visibleFile(r, visitor)
	if err != nil {
		return nil, err
	}

	return m.fileAnswer(r, visitor, stored.ID)
}

type fileInput struct {
	Name  validation.Sometimes[string]  `json:"name"`
	Notes validation.Sometimes[*string] `json:"notes"`
}

func (i *fileInput) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Name, rule.Required, rule.Max(maxNameLength)),
		rule.Field(&i.Notes, rule.Max(maxNotesLength)),
	)
}

func (m *FileManager) putFile(r *web.Request, visitor visitor) (any, error) {
	stored, volume, err := m.writableFile(r, visitor)
	if err != nil {
		return nil, err
	}
	given, err := r.Validate[fileInput]()
	if err != nil {
		return nil, err
	}
	name := stored.Name
	if given.Name.Present && strings.TrimSpace(given.Name.Value) != stored.Name {
		if name, err = cleanName(r, "name", given.Name.Value, volume); err != nil {
			return nil, err
		}
	}

	err = completely(r, func(ctx context.Context) error {
		if given.Notes.Present {
			var notes *string
			if text := strings.TrimSpace(valueOr(given.Notes.Value, "")); text != "" {
				notes = &text
			}
			if err := m.update(ctx, filesTable, stored.ID, db.Values{"notes": notes}); err != nil {
				return err
			}
		}
		if name == stored.Name {
			return nil
		}
		parent, err := m.activeFolder(ctx, volume, stored.FolderID)
		if err != nil {
			return err
		}

		return m.moveFile(ctx, stored, location{volume: volume, folder: parent}, name)
	})
	if err != nil {
		return nil, err
	}

	return m.fileAnswer(r, visitor, stored.ID)
}

func (m *FileManager) showContent(r *web.Request, visitor visitor) (*web.Response, error) {
	stored, volume, err := m.visibleFile(r, visitor)
	if err != nil {
		return nil, err
	}
	if stored.Path == nil {
		return nil, errNotFound
	}

	contentType := stored.MimeType
	if strings.HasPrefix(contentType, "text/") {
		contentType += "; charset=utf-8"
	}
	response := web.DiskDownload(volume.disk(), *stored.Path, stored.Name).
		WithHeader("Content-Type", contentType).
		WithHeader("Cache-Control", contentCacheControl)
	if download, _ := strconv.ParseBool(r.URL.Query().Get("download")); download {
		return response, nil
	}
	response = response.WithHeader("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": stored.Name}))
	if !stored.isPDF() {
		return response, nil
	}

	// Browsers refuse to show a PDF in the sandbox that every other file is served with.
	return response.Then(func(_ *web.Request, res *web.Response) error {
		res.Header.Del("Content-Security-Policy")

		return nil
	}), nil
}

func (m *FileManager) showThumbnail(r *web.Request, visitor visitor) (*web.Response, error) {
	stored, volume, err := m.visibleFile(r, visitor)
	if err != nil {
		return nil, err
	}
	if stored.ThumbnailPath == nil {
		return nil, errNotFound
	}

	return web.DiskFile(volume.disk(), *stored.ThumbnailPath).WithHeader("Cache-Control", thumbnailCacheControl), nil
}

// ----- Comments -----

type commentInput struct {
	Body string `json:"body"`
}

func (i *commentInput) Rules() validation.Rules {
	return validation.For(i, rule.Field(&i.Body, rule.Required, rule.Max(maxCommentLength)))
}

func (m *FileManager) storeComment(r *web.Request, visitor visitor) (any, error) {
	stored, _, err := m.writableFile(r, visitor)
	if err != nil {
		return nil, err
	}
	given, err := r.Validate[commentInput]()
	if err != nil {
		return nil, err
	}
	_, err = m.insert(r, commentsTable, db.Values{"file_id": stored.ID, "user_id": visitor.id, "body": strings.TrimSpace(given.Body)})
	if err != nil {
		return nil, err
	}

	return m.fileAnswer(r, visitor, stored.ID)
}

func (m *FileManager) destroyComment(r *web.Request, visitor visitor) (any, error) {
	id, err := r.PathInt("comment")
	if err != nil {
		return nil, err
	}
	written, err := firstOrNil[comment](r, m.table(commentsTable).WhereEq("id", id))
	if err != nil {
		return nil, err
	}
	if written == nil {
		return nil, errNotFound
	}
	stored, err := firstOrNil[file](r, m.files().WhereEq("id", written.FileID))
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, errNotFound
	}
	if !visitor.canWrite(stored.Volume) || valueOr(written.UserID, 0) != visitor.id {
		return nil, errForbidden
	}
	if _, err := m.table(commentsTable).WhereEq("id", id).Delete(r); err != nil {
		return nil, err
	}

	return m.fileAnswer(r, visitor, stored.ID)
}

// ----- Query strings -----

func (m *FileManager) locationInQuery(r *web.Request, visitor visitor) (location, error) {
	query := r.URL.Query()
	volume := query.Get("volume")
	var folderID *int64
	if given := query.Get("folder"); given != "" {
		id, err := strconv.ParseInt(given, 10, 64)
		if err != nil {
			return location{}, invalid.Field(r, "folder", "The :attribute field must be an integer.", "attribute", "folder")
		}
		folderID = &id
	}

	return m.locate(r, visitor, &volume, folderID)
}

func numbersInQuery(r *web.Request, name string) ([]int64, error) {
	var ids []int64
	for key, values := range r.URL.Query() {
		if key != name && !strings.HasPrefix(key, name+"[") {
			continue
		}
		for _, value := range values {
			id, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, invalid.Field(r, name, "The :attribute field must be an integer.", "attribute", name)
			}
			ids = append(ids, id)
		}
	}

	return ids, nil
}
