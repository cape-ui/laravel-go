package filemanager

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"go.laravel.com/urls"
	"go.laravel.com/web"
)

const idPlaceholder = "__ID__"

type PageProps struct {
	PageURL     string            `json:"pageUrl"`
	Initial     Initial           `json:"initial"`
	TileSize    Range             `json:"tileSize"`
	Preferences Preferences       `json:"preferences"`
	MayTransfer bool              `json:"mayTransfer"`
	PaneWidths  PaneWidths        `json:"paneWidths"`
	Endpoints   map[string]string `json:"endpoints"`
}

type Initial struct {
	Contents Contents     `json:"contents"`
	FileID   *int64       `json:"fileId"`
	Preview  bool         `json:"preview"`
	Volumes  []VolumeTree `json:"volumes"`
}

type PaneWidths struct {
	Info PaneWidth `json:"info"`
	Tree PaneWidth `json:"tree"`
}

func Page(r *web.Request) (PageProps, error) {
	m := From(r)
	visitor, err := m.enter(r)
	if err != nil {
		return PageProps{}, err
	}
	if len(visitor.volumes) == 0 {
		return PageProps{}, errForbidden
	}
	at, opened, err := m.placeOnPage(r, visitor)
	if err != nil {
		return PageProps{}, err
	}
	if err := m.scanFolder(r, at); err != nil {
		return PageProps{}, err
	}

	props := PageProps{
		TileSize:    tileSize,
		MayTransfer: visitor.mayTransfer,
		PaneWidths:  PaneWidths{Info: infoWidths, Tree: treeWidths},
	}
	if props.PageURL, err = m.pageURL(r, nil); err != nil {
		return props, err
	}
	if props.Endpoints, err = m.endpoints(r); err != nil {
		return props, err
	}
	if props.Preferences, err = m.preferences(r, visitor); err != nil {
		return props, err
	}
	if props.Initial.Contents, err = m.contents(r, visitor, at); err != nil {
		return props, err
	}
	if opened != nil {
		props.Initial.FileID = &opened.ID
		props.Initial.Preview, _ = strconv.ParseBool(r.URL.Query().Get("preview"))
	}
	props.Initial.Volumes, err = m.trees(r, visitor)

	return props, err
}

// An outdated link still opens the page, at the closest place that exists.
func (m *FileManager) placeOnPage(r *web.Request, visitor visitor) (location, *file, error) {
	query := r.URL.Query()
	at := location{volume: visitor.volumes[0]}
	if volume, ok := visitor.volume(query.Get("volume")); ok {
		at.volume = volume
	}

	if id, err := strconv.ParseInt(query.Get("file"), 10, 64); err == nil {
		opened, err := firstOrNil[file](r, m.files().WhereIn("volume", visitor.volumeKeys()).WhereEq("id", id))
		if err != nil {
			return at, nil, err
		}
		if opened != nil {
			at.volume, _ = visitor.volume(opened.Volume)
			at.folder, err = m.activeFolder(r, at.volume, opened.FolderID)

			return at, opened, err
		}
	}
	if id, err := strconv.ParseInt(query.Get("folder"), 10, 64); err == nil {
		at.folder, err = m.activeFolder(r, at.volume, &id)

		return at, nil, err
	}

	return at, nil, nil
}

func (m *FileManager) pageURL(ctx context.Context, parameters url.Values) (string, error) {
	link, err := urls.Route(ctx, m.cfg.PageRoute)
	if err != nil || len(parameters) == 0 {
		return link, err
	}

	return link + "?" + parameters.Encode(), nil
}

func (m *FileManager) endpoints(ctx context.Context) (map[string]string, error) {
	plain := map[string]string{
		"contents":              routeContents,
		"search":                routeSearch,
		"view":                  routeView,
		"preferences":           routePreferences,
		"folders":               routeFolders,
		"foldersStore":          routeFolderStore,
		"foldersStoreWithItems": routeFolderWithItems,
		"itemsMove":             routeItemsMove,
		"itemsCopy":             routeItemsCopy,
		"itemsEstimate":         routeItemsEstimate,
		"itemsDestroy":          routeItemsDestroy,
		"itemsZip":              routeItemsZip,
		"trash":                 routeTrash,
		"trashRestore":          routeTrashRestore,
		"trashPurge":            routeTrashPurge,
		"trashEmpty":            routeTrashEmpty,
		"filesStore":            routeFileStore,
	}
	ofRecords := map[string][2]string{
		"foldersRename":   {routeFolderRename, "folder"},
		"filesShow":       {routeFileShow, "file"},
		"filesUpdate":     {routeFileUpdate, "file"},
		"commentsStore":   {routeCommentStore, "file"},
		"commentsDestroy": {routeCommentDestroy, "comment"},
	}

	addresses := make(map[string]string, len(plain)+len(ofRecords))
	for name, route := range plain {
		address, err := m.url(ctx, route)
		if err != nil {
			return nil, err
		}
		addresses[name] = address
	}
	for name, route := range ofRecords {
		address, err := m.url(ctx, route[0], route[1], idPlaceholder)
		if err != nil {
			return nil, err
		}
		addresses[name] = strings.ReplaceAll(address, url.PathEscape(idPlaceholder), idPlaceholder)
	}

	return addresses, nil
}
