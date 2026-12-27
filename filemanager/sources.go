package filemanager

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/lang"

	"github.com/cape-ui/laravel-go/search"
)

func FileSource() search.Source {
	return search.Source{Key: "files", Label: "Files", Visible: mayEnter, Search: searchNames}
}

func FileContentSource() search.Source {
	return search.Source{Key: "file-contents", Label: "Inside files", Visible: mayEnter, Search: searchTexts}
}

func mayEnter(ctx context.Context) (bool, error) {
	return allowed(ctx, From(ctx).cfg.Access)
}

func searchNames(ctx context.Context, query string, limit int) ([]search.Hit, error) {
	m := From(ctx)
	visitor, err := m.enter(ctx)
	if err != nil {
		return nil, err
	}
	matching, err := m.match(ctx, query)
	if err != nil {
		return nil, err
	}

	folders, err := matching.foldersMatching(m.folders()).WhereIn("volume", visitor.volumeKeys()).OrderBy("name").Limit(limit).Get[folder](ctx)
	if err != nil {
		return nil, err
	}
	var hits []search.Hit
	for _, item := range folders {
		link, err := m.pageURL(ctx, url.Values{"volume": {item.Volume}, "folder": {strconv.FormatInt(item.ID, 10)}})
		if err != nil {
			return nil, err
		}
		hits = append(hits, search.Hit{Title: item.Name, URL: link, Subtitle: m.whereabouts(ctx, matching, item.Volume, item.ParentID), Icon: "o-folder"})
	}

	files, err := m.fileHits(ctx, matching, matching.files(m.files(), false).WhereIn("volume", visitor.volumeKeys()), limit, "o-document")
	if err != nil {
		return nil, err
	}
	hits = append(hits, files...)

	return hits[:min(len(hits), limit)], nil
}

func searchTexts(ctx context.Context, query string, limit int) ([]search.Hit, error) {
	m := From(ctx)
	visitor, err := m.enter(ctx)
	if err != nil {
		return nil, err
	}
	matching, err := m.match(ctx, query)
	if err != nil {
		return nil, err
	}
	worded := matching.filesByText(m.files()).
		WhereIn("volume", visitor.volumeKeys()).
		WhereNotIn("id", matching.files(m.files(), false).Select("id"))

	return m.fileHits(ctx, matching, worded, limit, "o-document-magnifying-glass")
}

func (m *FileManager) fileHits(ctx context.Context, matching *matcher, query *db.Query, limit int, icon string) ([]search.Hit, error) {
	files, err := query.OrderBy("name").Limit(limit).Get[file](ctx)
	if err != nil {
		return nil, err
	}

	hits := make([]search.Hit, 0, len(files))
	for _, item := range files {
		parameters := url.Values{"volume": {item.Volume}, "file": {strconv.FormatInt(item.ID, 10)}, "preview": {"1"}}
		if item.FolderID != nil {
			parameters.Set("folder", strconv.FormatInt(*item.FolderID, 10))
		}
		link, err := m.pageURL(ctx, parameters)
		if err != nil {
			return nil, err
		}
		hits = append(hits, search.Hit{Title: item.Name, URL: link, Subtitle: m.whereabouts(ctx, matching, item.Volume, item.FolderID), Icon: icon})
	}

	return hits, nil
}

func (m *FileManager) whereabouts(ctx context.Context, matching *matcher, volumeKey string, folderID *int64) string {
	volume, _ := m.volume(volumeKey)

	return strings.Join(append([]string{lang.Get(ctx, volume.Name)}, matching.path(folderID)...), " › ")
}
