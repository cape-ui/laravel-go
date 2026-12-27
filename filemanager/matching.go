package filemanager

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/db"
)

const (
	maxTerms      = 8
	maxFound      = 200
	snippetBefore = 30
	snippetAfter  = 90
)

type matcher struct {
	m       *FileManager
	terms   []string
	folders map[int64]folder
	inPath  map[string][]int64
}

func (m *FileManager) match(ctx context.Context, query string) (*matcher, error) {
	folders, err := m.folders().OrderBy("id").Get[folder](ctx)
	if err != nil {
		return nil, err
	}

	matching := &matcher{m: m, terms: termsOf(query), folders: make(map[int64]folder, len(folders)), inPath: map[string][]int64{}}
	for _, item := range folders {
		matching.folders[item.ID] = item
	}
	for _, term := range matching.terms {
		matching.inPath[term] = []int64{}
		for _, item := range folders {
			if slices.ContainsFunc(matching.path(&item.ID), func(name string) bool { return strings.Contains(lower(name), term) }) {
				matching.inPath[term] = append(matching.inPath[term], item.ID)
			}
		}
	}

	return matching, nil
}

func termsOf(query string) []string {
	var terms []string
	for _, term := range strings.Fields(lower(query)) {
		if !slices.Contains(terms, term) && len(terms) < maxTerms {
			terms = append(terms, term)
		}
	}

	return terms
}

func lower(text string) string {
	return strings.Map(unicode.ToLower, text)
}

func (f *matcher) path(id *int64) []string {
	names := []string{}
	for id != nil {
		above, ok := f.folders[*id]
		if !ok {
			break
		}
		names = append(names, above.Name)
		id = above.ParentID
	}
	slices.Reverse(names)

	return names
}

// ----- Conditions -----

func (f *matcher) ownFields(withContent bool, term string) func(query *db.Query) *db.Query {
	return func(query *db.Query) *db.Query {
		query = query.WhereContains("name", term).OrWhereGroup(func(query *db.Query) *db.Query {
			return query.WhereContains("notes", term)
		})
		if !withContent {
			return query
		}

		return query.OrWhereGroup(func(query *db.Query) *db.Query {
			return query.WhereIn("id", f.m.table(contentsTable).Select("file_id").WhereContains("text", term))
		})
	}
}

func (f *matcher) files(query *db.Query, withContent bool) *db.Query {
	for _, term := range f.terms {
		query = query.WhereGroup(func(query *db.Query) *db.Query {
			return query.WhereGroup(f.ownFields(withContent, term)).OrWhereGroup(func(query *db.Query) *db.Query {
				return query.WhereIn("folder_id", f.inPath[term])
			})
		})
	}

	// At least one term must hit the file itself, so a folder name alone never lists that folder's whole content.
	return query.WhereGroup(func(query *db.Query) *db.Query {
		for _, term := range f.terms {
			query = query.OrWhereGroup(f.ownFields(withContent, term))
		}

		return query
	})
}

func (f *matcher) filesByText(query *db.Query) *db.Query {
	return f.files(query, true).WhereIn("id", f.m.table(contentsTable).Select("file_id"))
}

func (f *matcher) foldersMatching(query *db.Query) *db.Query {
	for _, term := range f.terms {
		query = query.WhereIn("id", f.inPath[term])
	}

	return query.WhereGroup(func(query *db.Query) *db.Query {
		for _, term := range f.terms {
			query = query.OrWhereGroup(func(query *db.Query) *db.Query {
				return query.WhereContains("name", term)
			})
		}

		return query
	})
}

// ----- Search inside the file manager -----

type foundFolder struct {
	folderEntry

	ParentID *int64   `json:"parentId"`
	Path     []string `json:"path"`
}

type foundFile struct {
	fileEntry

	ParentID *int64   `json:"parentId"`
	Path     []string `json:"path"`
}

type foundText struct {
	foundFile

	Snippet string `json:"snippet"`
}

type found struct {
	Folders      []foundFolder `json:"folders"`
	Files        []foundFile   `json:"files"`
	ContentFiles []foundText   `json:"contentFiles"`
}

func (m *FileManager) find(ctx context.Context, within location, query string) (found, error) {
	answer := found{Folders: []foundFolder{}, Files: []foundFile{}, ContentFiles: []foundText{}}
	matching, err := m.match(ctx, query)
	if err != nil {
		return answer, err
	}
	below := func(query *db.Query, _ string) *db.Query { return query.WhereEq("volume", within.volume.Key) }
	if within.folder != nil {
		scope, err := m.descendantIDs(ctx, within.folder.ID)
		if err != nil {
			return answer, err
		}
		below = func(query *db.Query, column string) *db.Query {
			return query.WhereEq("volume", within.volume.Key).WhereIn(column, scope)
		}
	}

	folders, err := below(matching.foldersMatching(m.folders()), "parent_id").OrderBy("name").Limit(maxFound).Get[folder](ctx)
	if err != nil {
		return answer, err
	}
	folderEntries, err := m.folderEntries(ctx, folders)
	if err != nil {
		return answer, err
	}
	for i, entry := range folderEntries {
		answer.Folders = append(answer.Folders, foundFolder{folderEntry: entry, ParentID: folders[i].ParentID, Path: matching.path(folders[i].ParentID)})
	}

	named, err := below(matching.files(m.files(), false), "folder_id").OrderBy("name").Limit(maxFound).Get[file](ctx)
	if err != nil {
		return answer, err
	}
	if answer.Files, err = m.foundFiles(ctx, matching, named); err != nil {
		return answer, err
	}

	listed := make([]int64, 0, len(named))
	for _, item := range named {
		listed = append(listed, item.ID)
	}
	worded, err := below(matching.filesByText(m.files()).WhereNotIn("id", listed), "folder_id").OrderBy("name").Limit(maxFound).Get[file](ctx)
	if err != nil {
		return answer, err
	}
	entries, err := m.foundFiles(ctx, matching, worded)
	if err != nil {
		return answer, err
	}
	for _, entry := range entries {
		text, err := m.table(contentsTable).WhereEq("file_id", entry.ID).Value[string](ctx, "text")
		if err != nil {
			return answer, err
		}
		answer.ContentFiles = append(answer.ContentFiles, foundText{foundFile: entry, Snippet: snippet(text, matching.terms)})
	}

	return answer, nil
}

func (m *FileManager) foundFiles(ctx context.Context, matching *matcher, files []file) ([]foundFile, error) {
	entries, err := m.fileEntries(ctx, files)
	if err != nil {
		return nil, err
	}

	hits := make([]foundFile, 0, len(files))
	for i, entry := range entries {
		hits = append(hits, foundFile{fileEntry: entry, ParentID: files[i].FolderID, Path: matching.path(files[i].FolderID)})
	}

	return hits, nil
}

func snippet(text string, terms []string) string {
	position, length := 0, 0
	searched := lower(text)
	for _, term := range terms {
		if at := strings.Index(searched, term); at >= 0 {
			position, length = utf8.RuneCountInString(searched[:at]), utf8.RuneCountInString(term)

			break
		}
	}

	letters := []rune(text)
	start := max(0, position-snippetBefore)
	end := min(len(letters), position+length+snippetAfter)
	excerpt := strings.TrimSpace(string(letters[start:end]))
	if start > 0 {
		excerpt = "…" + excerpt
	}
	if end < len(letters) {
		excerpt += "…"
	}

	return excerpt
}
