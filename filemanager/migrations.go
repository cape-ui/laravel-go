package filemanager

import (
	"cmp"
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

type Tables struct {
	Prefix string
	Users  string
}

func (t Tables) orDefaults() Tables {
	return Tables{Prefix: cmp.Or(t.Prefix, "filemanager_"), Users: cmp.Or(t.Users, "users")}
}

func (t Tables) name(table string) string {
	return t.Prefix + table
}

func Migrations(names Tables) []db.Migration {
	return []db.Migration{{Name: "2026_12_27_000000_create_filemanager_tables", Run: names.orDefaults().create}}
}

func (t Tables) create(ctx context.Context) error {
	folders, files, users := t.name(foldersTable), t.name(filesTable), t.Users

	tables := []struct {
		name   string
		define func(table *schema.Blueprint)
	}{
		{foldersTable, func(table *schema.Blueprint) {
			table.ID()
			table.String("volume").Length(maxVolumeKeyLength).Index()
			table.ForeignID("parent_id").Nullable().References(folders).CascadeOnDelete()
			table.String("name")
			table.String("disk_path").Length(maxFolderPathLength).Nullable()
			table.ForeignID("created_by_id").Nullable().References(users).NullOnDelete()
			table.Timestamps()
			trashColumns(table, users)
		}},
		{filesTable, func(table *schema.Blueprint) {
			table.ID()
			table.String("volume").Length(maxVolumeKeyLength).Index()
			table.ForeignID("folder_id").Nullable().References(folders).CascadeOnDelete()
			table.String("name")
			table.String("path").Length(maxFilePathLength).Nullable()
			table.String("thumbnail_path").Length(maxFilePathLength).Nullable()
			table.String("mime_type")
			table.BigInteger("size").Unsigned()
			table.Integer("width").Unsigned().Nullable()
			table.Integer("height").Unsigned().Nullable()
			table.String("taken_at").Length(32).Nullable()
			table.String("camera").Nullable()
			table.String("fingerprint").Length(191).Nullable().Index()
			table.Text("notes").Nullable()
			table.ForeignID("uploaded_by_id").Nullable().References(users).NullOnDelete()
			table.Timestamps()
			trashColumns(table, users)
		}},
		{commentsTable, func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("file_id").References(files).CascadeOnDelete()
			table.ForeignID("user_id").Nullable().References(users).NullOnDelete()
			table.Text("body")
			table.Timestamps()
		}},
		{contentsTable, func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("file_id").Unique().References(files).CascadeOnDelete()
			table.LongText("text")
			table.Timestamps()
		}},
		{viewSettingsTable, func(table *schema.Blueprint) {
			table.ID()
			table.String("volume").Length(maxVolumeKeyLength).Index()
			table.ForeignID("user_id").References(users).CascadeOnDelete()
			table.ForeignID("folder_id").Nullable().References(folders).CascadeOnDelete()
			table.String("mode").Length(10)
			table.SmallInteger("tile_size").Unsigned()
			table.String("sort_by").Length(10).Default(defaultSort)
			table.String("sort_direction").Length(4).Default(defaultDirection)
			table.Timestamps()
			table.Index("user_id", "folder_id")
		}},
		{preferencesTable, func(table *schema.Blueprint) {
			table.ID()
			table.ForeignID("user_id").Unique().References(users).CascadeOnDelete()
			table.SmallInteger("info_width").Unsigned().Nullable()
			table.Boolean("info_open").Default(true)
			table.SmallInteger("tree_width").Unsigned().Nullable()
			table.JSON("tabs").Nullable()
			table.SmallInteger("active_tab").Unsigned().Default(0)
			table.Timestamps()
		}},
	}

	for _, table := range tables {
		// Tables made by laravel-php stay as they are, with everything in them.
		exists, err := schema.HasTable(ctx, t.name(table.name))
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := schema.Create(ctx, t.name(table.name), table.define); err != nil {
			return err
		}
	}

	return nil
}

func trashColumns(table *schema.Blueprint, users string) {
	table.Timestamp("deleted_at").Nullable().Index()
	table.Boolean("trash_root").Default(false)
	table.ForeignID("deleted_by_id").Nullable().References(users).NullOnDelete()
}
