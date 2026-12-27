package filemanager_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/processtest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/cape-ui/laravel-go/filemanager"
	"github.com/cape-ui/laravel-go/internal/testapp"
	"github.com/cape-ui/laravel-go/search"
)

type desk struct {
	*laraveltest.Client

	t         *testing.T
	processes *processtest.Fake
}

func named(check func(name string) bool) func(ctx context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		return check(auth.User[testapp.User](ctx).Name), nil
	}
}

func newDesk(t *testing.T, change ...func(cfg *filemanager.Config)) desk {
	t.Helper()

	settings := append([]func(cfg *filemanager.Config){func(cfg *filemanager.Config) {
		cfg.Access = named(func(name string) bool { return name != "Outsider" })
		cfg.Volumes = []filemanager.Volume{
			{Key: "files", Name: "Files", Disk: "filemanager"},
			{Key: "archive", Name: "Archive", Disk: "archive", Visible: named(func(name string) bool { return strings.HasPrefix(name, "Member") })},
			{Key: "shared", Name: "Shared", Disk: "shared", Direct: true, Root: "Projects"},
		}
	}}, change...)

	client := testapp.New(t, routes,
		laraveltest.Env(map[string]string{"FILEMANAGER_HASH_SALT": "test-salt"}),
		laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
			options.Packages = append(options.Packages, filemanager.New(settings...))
			options.Migrations = append(options.Migrations, filemanager.Migrations(filemanager.Tables{})...)
			options.Configure = func(cfg *config.Config, _ *config.Env) {
				for _, name := range []string{"filemanager", "archive", "shared"} {
					cfg.Filesystems.Disks[name] = config.LocalDisk{Root: "storage/" + name}
				}
			}
		}),
		laraveltest.FakeDisk("filemanager", "archive", "shared"),
	)

	return desk{Client: client, t: t, processes: processtest.New(client)}
}

func routes(route *routing.Router) {
	finder := search.Endpoint{Sources: []search.Source{filemanager.FileSource(), filemanager.FileContentSource()}}
	route.Get("/search", finder.Search)
	route.Get("/files", func(r *web.Request) *web.Response {
		props, err := filemanager.Page(r)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(props)
	}).Name("files")
	filemanager.Routes(route.Prefix("/files/api"))
}

func (d desk) as(name string) desk {
	d.t.Helper()
	d.Client = d.ActingAs(testapp.Member(d.t, d.Client, func(user *testapp.User) {
		if name != "" {
			user.Name = name
		}
	}))

	return d
}

func (d desk) asMember() desk { return d.as("") }

func (d desk) userID() int64 {
	id, err := strconv.ParseInt(auth.ID(d.Context()), 10, 64)
	if err != nil {
		d.t.Fatal(err)
	}

	return id
}

// ----- Requests -----

func (d desk) read(name string, query ...string) *webtest.Response {
	d.t.Helper()
	parameters := url.Values{}
	for i := 0; i+1 < len(query); i += 2 {
		parameters.Add(query[i], query[i+1])
	}

	return d.GetJSON(d.Route("filemanager."+name) + "?" + parameters.Encode())
}

func (d desk) address(name string, parameters ...any) string {
	return strings.Replace(d.Route(name, parameters...), "http://localhost", "http://example.com", 1)
}

func (d desk) upload(fields url.Values, files ...webtest.File) *webtest.Response {
	d.t.Helper()
	for i := range files {
		files[i].Field = "files[]"
	}

	return d.WithHeader("Accept", "application/json").Upload(d.Route("filemanager.files.store"), fields, files...)
}

func (d desk) uploaded(folderID int64, name, content string) int64 {
	d.t.Helper()
	fields := url.Values{}
	if folderID != 0 {
		fields.Set("folder_id", id(folderID))
	}
	d.upload(fields, webtest.File{Name: name, Content: []byte(content)}).AssertOK()

	return d.lastFile()
}

type body = map[string]any

func id(number int64) string { return strconv.FormatInt(number, 10) }

// ----- Records -----

func (d desk) folder(name string, parentID int64) int64 {
	return d.folderOn("files", name, parentID)
}

func (d desk) folderOn(volume, name string, parentID int64) int64 {
	d.t.Helper()
	now := date.Now(d.Context())
	values := db.Values{"volume": volume, "name": name, "created_at": now, "updated_at": now}
	if parentID != 0 {
		values["parent_id"] = parentID
	}
	made, err := db.Table("filemanager_folders").InsertGetID(d.Context(), values)
	if err != nil {
		d.t.Fatal(err)
	}

	return made
}

func (d desk) lastFile() int64 {
	d.t.Helper()
	last, err := db.Table("filemanager_files").OrderByDesc("id").Limit(1).Value[int64](d.Context(), "id")
	if err != nil {
		d.t.Fatal(err)
	}

	return last
}

func (d desk) value[T any](table string, id int64, column string) T {
	d.t.Helper()
	value, err := db.Table("filemanager_"+table).WhereEq("id", id).Value[T](d.Context(), column)
	if err != nil {
		d.t.Fatalf("%s %d: %v", table, id, err)
	}

	return value
}

func (d desk) names(table, volume string) []string {
	d.t.Helper()
	names, err := db.Table("filemanager_"+table).WhereNull("deleted_at").WhereEq("volume", volume).Pluck[string](d.Context(), "name")
	if err != nil {
		d.t.Fatal(err)
	}
	slices.Sort(names)

	return names
}

func (d desk) idOf(table, name string) int64 {
	d.t.Helper()
	found, err := db.Table("filemanager_"+table).WhereNull("deleted_at").WhereEq("name", name).Value[int64](d.Context(), "id")
	if err != nil {
		d.t.Fatalf("%s %q: %v", table, name, err)
	}

	return found
}

func (d desk) change(table string, id int64, values db.Values) {
	d.t.Helper()
	if _, err := db.Table("filemanager_"+table).WhereEq("id", id).Update(d.Context(), values); err != nil {
		d.t.Fatal(err)
	}
}

func (d desk) put(disk string, contents map[string]string) {
	d.t.Helper()
	for path, content := range contents {
		if err := d.Disk(disk).Put(d.Context(), path, []byte(content)); err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d desk) onDisk(disk string) []string {
	d.t.Helper()
	paths := []string{}
	for path, err := range d.Disk(disk).AllFiles(d.Context(), "") {
		if err != nil {
			d.t.Fatal(err)
		}
		if !strings.Contains(path, ".laravel-islands-filemanager/") {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)

	return paths
}

// ----- Content -----

func equal[T any](t *testing.T, got, want []T) {
	t.Helper()
	if len(got) != len(want) || !slices.EqualFunc(got, want, func(a, b T) bool { return any(a) == any(b) }) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func zipped(t *testing.T, parts ...string) []byte {
	t.Helper()
	var content bytes.Buffer
	packed := zip.NewWriter(&content)
	for i := 0; i+1 < len(parts); i += 2 {
		entry, err := packed.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, parts[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := packed.Close(); err != nil {
		t.Fatal(err)
	}

	return content.Bytes()
}
