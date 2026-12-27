package filemanager

import (
	"context"
	"encoding/json"

	"go.laravel.com/date"
	"go.laravel.com/db"
)

const (
	defaultMode      = "list"
	defaultTile      = 160
	defaultSort      = "added"
	defaultDirection = "desc"
	minTile          = 96
	maxTile          = 320

	maxTabs = 20
)

var (
	viewModes      = []string{"list", "grid"}
	viewSorts      = []string{"name", "owner", "modified", "added", "size", "kind"}
	viewDirections = []string{"asc", "desc"}

	tileSize   = Range{Min: minTile, Max: maxTile}
	infoWidths = PaneWidth{Min: 240, Max: 640, Default: 288}
	treeWidths = PaneWidth{Min: 160, Max: 480, Default: 224}
)

type Range struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type PaneWidth struct {
	Min     int `json:"min"`
	Max     int `json:"max"`
	Default int `json:"default"`
}

// ----- View of a folder -----

type View struct {
	Mode          string `json:"mode"`
	TileSize      int    `json:"tileSize"`
	SortBy        string `json:"sortBy"`
	SortDirection string `json:"sortDirection"`
}

func (m *FileManager) viewSetting(userID int64, at location) *db.Query {
	return whereNullable(m.table(viewSettingsTable).WhereEq("user_id", userID).WhereEq("volume", at.volume.Key), "folder_id", at.folderID())
}

func (m *FileManager) view(ctx context.Context, userID int64, at location) (View, error) {
	stored, err := firstOrNil[View](ctx, m.viewSetting(userID, at).Select("mode", "tile_size", "sort_by", "sort_direction"))
	if err != nil || stored != nil {
		return valueOr(stored, View{}), err
	}

	return View{Mode: defaultMode, TileSize: defaultTile, SortBy: defaultSort, SortDirection: defaultDirection}, nil
}

func (m *FileManager) saveView(ctx context.Context, userID int64, at location, view View) error {
	values := db.Values{
		"mode":           view.Mode,
		"tile_size":      view.TileSize,
		"sort_by":        view.SortBy,
		"sort_direction": view.SortDirection,
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		stored, err := m.viewSetting(userID, at).LockForUpdate().Pluck[int64](ctx, "id")
		if err != nil {
			return err
		}
		if len(stored) > 0 {
			return m.update(ctx, viewSettingsTable, stored[0], values)
		}
		values["user_id"], values["volume"], values["folder_id"] = userID, at.volume.Key, at.folderID()
		_, err = m.insert(ctx, viewSettingsTable, values)

		return err
	})
}

// ----- Preferences -----

type Preferences struct {
	InfoWidth int   `json:"infoWidth"`
	InfoOpen  bool  `json:"infoOpen"`
	TreeWidth int   `json:"treeWidth"`
	Tabs      []Tab `json:"tabs"`
	ActiveTab int   `json:"activeTab"`
}

type Tab struct {
	Volume   string `json:"volume"`
	FolderID *int64 `json:"folderId"`
}

type storedTab struct {
	Volume   string `json:"volume"`
	FolderID *int64 `json:"folder_id"`
}

type storedPreferences struct {
	InfoWidth *int
	InfoOpen  bool
	TreeWidth *int
	Tabs      *string
	ActiveTab int
}

func (m *FileManager) preferences(ctx context.Context, visitor visitor) (Preferences, error) {
	stored, err := firstOrNil[storedPreferences](ctx, m.table(preferencesTable).
		Select("info_width", "info_open", "tree_width", "tabs", "active_tab").
		WhereEq("user_id", visitor.id))
	if err != nil {
		return Preferences{}, err
	}
	if stored == nil {
		stored = &storedPreferences{InfoOpen: true}
	}
	tabs, err := m.openableTabs(ctx, visitor, valueOr(stored.Tabs, ""))
	if err != nil {
		return Preferences{}, err
	}

	return Preferences{
		InfoWidth: valueOr(stored.InfoWidth, infoWidths.Default),
		InfoOpen:  stored.InfoOpen,
		TreeWidth: valueOr(stored.TreeWidth, treeWidths.Default),
		Tabs:      tabs,
		ActiveTab: min(stored.ActiveTab, max(0, len(tabs)-1)),
	}, nil
}

func (m *FileManager) openableTabs(ctx context.Context, visitor visitor, stored string) ([]Tab, error) {
	openable := []Tab{}
	var tabs []storedTab
	if stored == "" || json.Unmarshal([]byte(stored), &tabs) != nil {
		return openable, nil
	}

	var ids []int64
	for _, tab := range tabs {
		if tab.FolderID != nil {
			ids = append(ids, *tab.FolderID)
		}
	}
	folders, err := m.folders().WhereIn("id", ids).Get[folder](ctx)
	if err != nil {
		return nil, err
	}
	volumeOf := make(map[int64]string, len(folders))
	for _, open := range folders {
		volumeOf[open.ID] = open.Volume
	}

	for _, tab := range tabs {
		if _, ok := visitor.volume(tab.Volume); !ok {
			continue
		}
		if tab.FolderID == nil || volumeOf[*tab.FolderID] == tab.Volume {
			openable = append(openable, Tab(tab))
		}
	}

	return openable, nil
}

func (m *FileManager) savePreferences(ctx context.Context, userID int64, values db.Values) error {
	now := date.Now(ctx)
	changed := []string{"updated_at"}
	row := db.Values{"user_id": userID, "created_at": now, "updated_at": now}
	for column, value := range values {
		row[column] = value
		changed = append(changed, column)
	}
	_, err := m.table(preferencesTable).Upsert(ctx, []db.Values{row}, []string{"user_id"}, changed)

	return err
}
