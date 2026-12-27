package filemanager_test

import (
	"archive/zip"
	"context"
	"io"
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/webtest"

	"github.com/cape-ui/laravel-go/filemanager"
)

// ----- Rights -----

func TestWithoutAccessNothingOpensOrChanges(t *testing.T) {
	d := newDesk(t).asMember()
	folder := d.folder("Invoices", 0)
	file := d.uploaded(folder, "offer.txt", "offer")

	outsider := d.as("Outsider")
	for name, res := range outsider.everyRequest(folder, file) {
		if res.Status != 403 {
			t.Errorf("%s answers %d", name, res.Status)
		}
	}
	outsider.GetJSON("/files").AssertForbidden()
	outsider.GetJSON("/search?q=offer").AssertDontSee("offer.txt")
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": folder, "name": "Invoices", "deleted_at": nil})
}

func TestWithoutSigningInNothingAnswers(t *testing.T) {
	d := newDesk(t)
	folder := d.folder("Invoices", 0)

	for name, res := range d.everyRequest(folder, 1) {
		if res.Status != 401 {
			t.Errorf("%s answers %d", name, res.Status)
		}
	}
}

func TestAReaderChangesNothing(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) {
		cfg.Volumes[0].Writable = named(func(name string) bool { return name != "Reader" })
	}).asMember()
	folder := d.folder("Invoices", 0)
	file := d.uploaded(folder, "offer.txt", "offer")
	discarded := d.folder("Discarded", 0)
	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{discarded}}).AssertOK()

	reader := d.as("Reader")
	reader.read("contents").AssertOK().AssertJSONPath("data.canWrite", false)
	reader.Get(d.Route("filemanager.files.content", file)).AssertOK()
	for name, res := range map[string]*webtest.Response{
		"create a folder":   reader.PostJSON(d.Route("filemanager.folders.store"), body{"name": "New"}),
		"rename a folder":   reader.PutJSON(d.Route("filemanager.folders.rename", folder), body{"name": "New"}),
		"move into new":     reader.PostJSON(d.Route("filemanager.folders.store-with-items"), body{"files": []int64{file}}),
		"move":              reader.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}}),
		"move elsewhere":    reader.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}, "target_volume": "shared"}),
		"copy":              reader.PostJSON(d.Route("filemanager.items.copy"), body{"files": []int64{file}}),
		"delete":            reader.DeleteJSON(d.Route("filemanager.items.destroy"), body{"files": []int64{file}}),
		"see the trash":     reader.read("trash.index"),
		"restore":           reader.PostJSON(d.Route("filemanager.trash.restore"), body{"folders": []int64{discarded}}),
		"delete for good":   reader.DeleteJSON(d.Route("filemanager.trash.purge"), body{"folders": []int64{discarded}}),
		"empty the trash":   reader.DeleteJSON(d.Route("filemanager.trash.empty")),
		"upload":            reader.upload(nil, webtest.File{Name: "new.txt", Content: []byte("new")}),
		"rename a file":     reader.PutJSON(d.Route("filemanager.files.update", file), body{"name": "new.txt"}),
		"comment on a file": reader.PostJSON(d.Route("filemanager.comments.store", file), body{"body": "New"}),
	} {
		if res.Status != 403 {
			t.Errorf("a reader may %s: %d", name, res.Status)
		}
	}
	reader.PostJSON(d.Route("filemanager.items.copy"), body{"files": []int64{file}, "target_volume": "shared"}).AssertOK()

	d.AssertDatabaseCount("filemanager_folders", 2)
	d.AssertDatabaseCount("filemanager_comments", 0)
	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "name": "offer.txt", "volume": "files", "folder_id": folder, "deleted_at": nil})
}

func TestMovingBetweenVolumesNeedsItsOwnRight(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) {
		cfg.Transfer = func(context.Context) (bool, error) { return false, nil }
	}).asMember()
	folder := d.folder("Invoices", 0)
	items := body{"folders": []int64{folder}, "target_volume": "archive"}

	d.PutJSON(d.Route("filemanager.items.move"), items).AssertForbidden()
	d.PostJSON(d.Route("filemanager.items.copy"), items).AssertForbidden()
	d.PostJSON(d.Route("filemanager.folders.store-with-items"), body{"folders": []int64{folder}, "volume": "archive"}).AssertForbidden()
	d.PostJSON(d.Route("filemanager.items.copy"), body{"folders": []int64{folder}, "target_volume": "files"}).AssertOK()
	d.GetJSON("/files").AssertJSONPath("mayTransfer", false)
}

func TestAHiddenVolumeStaysOutOfReachByNumber(t *testing.T) {
	d := newDesk(t).asMember()
	folder := d.folderOn("archive", "Contracts", 0)
	d.upload(url.Values{"volume": {"archive"}, "folder_id": {id(folder)}}, webtest.File{Name: "salary.txt", Content: []byte("salary list")}).AssertOK()
	file := d.lastFile()

	guest := d.as("Guest")
	for name, res := range map[string]*webtest.Response{
		"details":     guest.GetJSON(d.Route("filemanager.files.show", file)),
		"content":     guest.GetJSON(d.Route("filemanager.files.content", file)),
		"thumbnail":   guest.GetJSON(d.Route("filemanager.files.thumbnail", file)),
		"rename":      guest.PutJSON(d.Route("filemanager.files.update", file), body{"name": "x.txt"}),
		"folder":      guest.PutJSON(d.Route("filemanager.folders.rename", folder), body{"name": "x"}),
		"list":        guest.read("contents", "volume", "archive", "folder", id(folder)),
		"other list":  guest.read("contents", "folder", id(folder)),
		"zip":         guest.GetJSON(d.Route("filemanager.items.zip") + "?folders[]=" + id(folder)),
		"copy":        guest.PostJSON(d.Route("filemanager.items.copy"), body{"files": []int64{file}, "target_volume": "files"}),
		"move":        guest.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}, "target_volume": "files"}),
		"upload":      guest.upload(url.Values{"volume": {"archive"}}, webtest.File{Name: "x.txt", Content: []byte("x")}),
		"into folder": guest.upload(url.Values{"folder_id": {id(folder)}}, webtest.File{Name: "x.txt", Content: []byte("x")}),
		"delete":      guest.DeleteJSON(d.Route("filemanager.items.destroy"), body{"files": []int64{file}}),
		"search":      guest.read("search", "volume", "archive", "q", "salary"),
	} {
		if res.Status != 403 && res.Status != 404 {
			t.Errorf("%s answers %d: %s", name, res.Status, res.Body)
		}
	}
	guest.GetJSON("/search?q=salary").AssertOK().AssertDontSee("salary.txt")
	guest.GetJSON("/files?volume=archive&file=" + id(file)).AssertOK().AssertDontSee("salary.txt")
}

func (d desk) everyRequest(folder, file int64) map[string]*webtest.Response {
	d.t.Helper()
	items := body{"folders": []int64{folder}, "files": []int64{file}, "target_volume": "shared", "action": "move"}

	return map[string]*webtest.Response{
		"contents":         d.read("contents"),
		"search":           d.read("search", "q", "offer"),
		"view":             d.PutJSON(d.Route("filemanager.view"), body{"mode": "grid", "tile_size": 200, "sort_by": "name", "sort_direction": "asc"}),
		"preferences":      d.PutJSON(d.Route("filemanager.preferences"), body{"info_open": false}),
		"folders":          d.read("folders.index"),
		"new folder":       d.PostJSON(d.Route("filemanager.folders.store"), body{"name": "New"}),
		"with items":       d.PostJSON(d.Route("filemanager.folders.store-with-items"), items),
		"rename folder":    d.PutJSON(d.Route("filemanager.folders.rename", folder), body{"name": "New"}),
		"move":             d.PutJSON(d.Route("filemanager.items.move"), items),
		"copy":             d.PostJSON(d.Route("filemanager.items.copy"), items),
		"estimate":         d.PostJSON(d.Route("filemanager.items.estimate"), items),
		"delete":           d.DeleteJSON(d.Route("filemanager.items.destroy"), items),
		"zip":              d.GetJSON(d.Route("filemanager.items.zip") + "?files[]=" + id(file)),
		"trash":            d.read("trash.index"),
		"restore":          d.PostJSON(d.Route("filemanager.trash.restore"), items),
		"purge":            d.DeleteJSON(d.Route("filemanager.trash.purge"), items),
		"empty":            d.DeleteJSON(d.Route("filemanager.trash.empty")),
		"upload":           d.upload(nil, webtest.File{Name: "new.txt", Content: []byte("new")}),
		"details":          d.GetJSON(d.Route("filemanager.files.show", file)),
		"update":           d.PutJSON(d.Route("filemanager.files.update", file), body{"name": "new.txt"}),
		"content":          d.GetJSON(d.Route("filemanager.files.content", file)),
		"thumbnail":        d.GetJSON(d.Route("filemanager.files.thumbnail", file)),
		"comment":          d.PostJSON(d.Route("filemanager.comments.store", file), body{"body": "New"}),
		"delete a comment": d.DeleteJSON(d.Route("filemanager.comments.destroy", 1)),
	}
}

// ----- Paths -----

func TestNamesNeverLeadOutOfTheVolume(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Projects/Customer/offer.txt": "offer", "Elsewhere/secret.txt": "secret"})
	d.Command("cape:files-scan shared").AssertSuccessful()
	customer, offer := d.idOf("folders", "Customer"), d.idOf("files", "offer.txt")

	for _, name := range []string{"..", ".", " .. ", "a\x00b", "a\nb", ".hidden", strings.Repeat("ä", 130)} {
		d.PostJSON(d.Route("filemanager.folders.store"), body{"volume": "shared", "name": name}).AssertInvalid("name")
		d.PutJSON(d.Route("filemanager.folders.rename", customer), body{"name": name}).AssertInvalid("name")
		d.PutJSON(d.Route("filemanager.files.update", offer), body{"name": name}).AssertInvalid("name")
	}
	equal(t, d.onDisk("shared"), []string{"Elsewhere/secret.txt", "Projects/Customer/offer.txt"})

	d.PutJSON(d.Route("filemanager.files.update", offer), body{"name": "../../Elsewhere/secret.txt"}).AssertInvalid("name")
	d.PutJSON(d.Route("filemanager.files.update", offer), body{"name": "/x/../../Elsewhere/secret.txt"}).AssertOK()
	d.PutJSON(d.Route("filemanager.folders.rename", customer), body{"name": `..\..\Elsewhere`}).AssertInvalid("name")
	d.PutJSON(d.Route("filemanager.folders.rename", customer), body{"name": "/etc"}).AssertOK()
	d.PostJSON(d.Route("filemanager.folders.store"), body{"volume": "shared", "name": "x/../../Elsewhere/new"}).AssertOK()
	for _, path := range d.onDisk("shared") {
		if path != "Elsewhere/secret.txt" && !strings.HasPrefix(path, "Projects/") {
			t.Errorf("%s lies outside the volume", path)
		}
	}
	d.Disk("shared").AssertContents("Elsewhere/secret.txt", "secret")
}

func TestUploadPathsNeverLeadOutOfTheVolume(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Elsewhere/secret.txt": "secret"})

	for _, given := range []string{"../../Elsewhere", "/Elsewhere", `..\..\Elsewhere`, "a/../../../Elsewhere", "./Elsewhere/."} {
		d.upload(url.Values{"volume": {"shared"}, "paths[]": {given}}, webtest.File{Name: "secret.txt", Content: []byte("overwritten")}).AssertOK()
	}
	d.upload(url.Values{"volume": {"shared"}, "paths[]": {"Projects/.git/hooks"}}, webtest.File{Name: "run.txt", Content: []byte("x")}).AssertInvalid("paths.0")
	d.upload(url.Values{"volume": {"shared"}}, webtest.File{Name: ".env", Content: []byte("x")}).AssertInvalid("files.0")
	d.upload(url.Values{"volume": {"shared"}}, webtest.File{Name: "../../Elsewhere/secret.txt", Content: []byte("overwritten")}).AssertOK()

	d.Disk("shared").AssertContents("Elsewhere/secret.txt", "secret")
	for _, path := range d.onDisk("shared") {
		if path != "Elsewhere/secret.txt" && !strings.HasPrefix(path, "Projects/") {
			t.Errorf("%s lies outside the volume", path)
		}
	}
}

func TestAZIPNamesNoPathOutside(t *testing.T) {
	d := newDesk(t).asMember()
	folder := d.folder("..", 0)
	file := d.uploaded(folder, "offer.txt", "offer")
	d.change("files", file, db.Values{"name": `../..\evil.txt`})

	res := d.Get(d.Route("filemanager.items.zip") + "?folders[]=" + id(folder)).AssertOK()

	equal(t, entriesOf(t, res), []string{"untitled/", "untitled/..-..-evil.txt=offer"})
}

// ----- Uploads -----

func TestUploadsAreLimited(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) {
		cfg.MaxUploadKilobytes = 2
		cfg.MaxRequestKilobytes = 6
	}).asMember()
	sized := func(kilobytes int) webtest.File { return webtest.FakeFile("", "large.txt", kilobytes) }

	d.upload(nil, sized(2)).AssertOK()
	d.upload(nil, sized(1), sized(3)).AssertInvalid("files.1")
	d.upload(nil, sized(2), sized(2), sized(2), sized(2)).AssertStatus(413)
	d.upload(nil).AssertInvalid("files")
	many := make([]webtest.File, 51)
	for i := range many {
		many[i] = webtest.File{Name: "small.txt", Content: []byte("x")}
	}
	if res := d.upload(nil, many...); res.Status != 413 && res.Status != 422 {
		t.Errorf("51 files answer %d", res.Status)
	}

	d.AssertDatabaseCount("filemanager_files", 1)
	if stored := d.onDisk("filemanager"); len(stored) != 1 {
		t.Errorf("stored: %v", stored)
	}
}

func TestTheTypeOfAnUploadComesFromItsContent(t *testing.T) {
	d := newDesk(t).asMember()
	page := d.uploaded(0, "holiday.jpg", "<!doctype html><script>alert(1)</script>")

	d.GetJSON(d.Route("filemanager.files.show", page)).AssertJSONPath("data.file.isImage", false).AssertJSONPath("data.file.thumbnailUrl", nil)
	d.Get(d.Route("filemanager.files.content", page)).AssertOK().
		AssertHeaderContains("Content-Type", "text/html").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeaderContains("Content-Security-Policy", "sandbox").
		AssertHeaderContains("Cache-Control", "private")
	d.Get(d.Route("filemanager.files.content", page) + "?download=1").AssertDownload("holiday.jpg")
}

func TestOnlyAPDFIsShownOutsideTheSandbox(t *testing.T) {
	d := newDesk(t).asMember()
	document := d.uploaded(0, "offer.pdf", "%PDF-1.7 offer")
	drawing := d.uploaded(0, "drawing.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)

	d.Get(d.Route("filemanager.files.content", document)).AssertOK().
		AssertHeader("Content-Type", "application/pdf").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeaderMissing("Content-Security-Policy")
	d.Get(d.Route("filemanager.files.content", drawing)).AssertOK().AssertHeaderContains("Content-Security-Policy", "sandbox")
}

func TestStoragePathsAreNotGuessable(t *testing.T) {
	d := newDesk(t).asMember()
	stored := d.value[string]("files", d.uploaded(0, "salary list.txt", "x"), "path")

	if strings.Contains(stored, "salary") || len(stored) < 32 {
		t.Errorf("stored at %q", stored)
	}
}

// ----- Settings -----

func TestAWrongSetupStopsTheStart(t *testing.T) {
	for problem, change := range map[string]func(cfg *filemanager.Config){
		"FILEMANAGER_HASH_SALT": func(cfg *filemanager.Config) { cfg.HashSalt = "" },
		"at least one volume":   func(cfg *filemanager.Config) { cfg.Volumes = nil },
		"used twice":            func(cfg *filemanager.Config) { cfg.Volumes = append(cfg.Volumes, cfg.Volumes[0]) },
		"is not configured":     func(cfg *filemanager.Config) { cfg.Volumes[0].Disk = "nowhere" },
		"leaves its disk":       func(cfg *filemanager.Config) { cfg.Volumes[0].Root = "../other" },
	} {
		_, err := laravel.New(laravel.Options{Packages: []laravel.Package{filemanager.New(func(cfg *filemanager.Config) {
			cfg.HashSalt = "test-salt"
			cfg.Volumes = []filemanager.Volume{{Key: "files", Name: "Files", Disk: "local"}}
			change(cfg)
		})}})
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("want an error about %q, got %v", problem, err)
		}
	}
}

func read(t *testing.T, entry *zip.File) string {
	t.Helper()
	source, err := entry.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	content, err := io.ReadAll(source)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}
