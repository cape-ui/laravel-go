package filemanager

import (
	"context"
	"slices"

	"go.laravel.com/db"
)

func (m *FileManager) parentOf(ctx context.Context, child *folder) (*folder, error) {
	if child.ParentID == nil {
		return nil, nil
	}

	return firstOrNil[folder](ctx, m.folders().WhereEq("id", *child.ParentID))
}

func (m *FileManager) ancestry(ctx context.Context, start *folder) ([]folder, error) {
	var chain []folder
	for step := start; step != nil; {
		chain = append(chain, *step)
		parent, err := m.parentOf(ctx, step)
		if err != nil {
			return nil, err
		}
		step = parent
	}
	slices.Reverse(chain)

	return chain, nil
}

func (m *FileManager) descendantIDs(ctx context.Context, root int64) ([]int64, error) {
	return collectLevels(ctx, root, m.folders)
}

func collectLevels(ctx context.Context, root int64, folders func() *db.Query) ([]int64, error) {
	ids := []int64{root}
	for level := ids; len(level) > 0; {
		children, err := folders().WhereIn("parent_id", level).Pluck[int64](ctx, "id")
		if err != nil {
			return nil, err
		}
		ids = append(ids, children...)
		level = children
	}

	return ids, nil
}

type treeFolder struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parentId"`
	Name     string `json:"name"`
	Depth    int    `json:"depth"`
}

func (m *FileManager) flattened(ctx context.Context, volume Volume) ([]treeFolder, error) {
	folders, err := m.folders().WhereEq("volume", volume.Key).OrderBy("name").Get[folder](ctx)
	if err != nil {
		return nil, err
	}

	// Folders without a parent share the key 0, which no row can have.
	children := map[int64][]folder{}
	for _, child := range folders {
		children[valueOr(child.ParentID, 0)] = append(children[valueOr(child.ParentID, 0)], child)
	}
	rows := make([]treeFolder, 0, len(folders))
	var walk func(parent int64, depth int)
	walk = func(parent int64, depth int) {
		for _, child := range children[parent] {
			rows = append(rows, treeFolder{ID: child.ID, ParentID: child.ParentID, Name: child.Name, Depth: depth})
			walk(child.ID, depth+1)
		}
	}
	walk(0, 0)

	return rows, nil
}

func (m *FileManager) freeFolderName(ctx context.Context, base string, at location) (string, error) {
	taken, err := m.foldersAt(at).Pluck[string](ctx, "name")
	if err != nil {
		return "", err
	}

	name := base
	for number := 2; ; number++ {
		occupied := slices.Contains(taken, name)
		if !occupied && at.volume.Direct {
			if occupied, err = occupiedOnDisk(ctx, at.volume, joinPath(at.directory(), name)); err != nil {
				return "", err
			}
		}
		if !occupied {
			return name, nil
		}
		name = numbered(base, number, "")
	}
}

func occupiedOnDisk(ctx context.Context, volume Volume, target string) (bool, error) {
	if exists, err := volume.disk().DirectoryExists(ctx, target); err != nil || exists {
		return exists, err
	}

	return volume.disk().Exists(ctx, target)
}

func valueOr[T any](pointer *T, fallback T) T {
	if pointer == nil {
		return fallback
	}

	return *pointer
}

func sameID(a, b *int64) bool {
	return valueOr(a, 0) == valueOr(b, 0)
}
