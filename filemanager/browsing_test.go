package filemanager_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/processtest"
	"go.laravel.com/webtest"

	"github.com/cape-ui/laravel-go/filemanager"
)

func TestAFolderListsWhatIsInsideAndThePathLeadingToIt(t *testing.T) {
	d := newDesk(t).asMember()
	suppliers := d.folder("Suppliers", 0)
	harbour := d.folder("Harbour", suppliers)
	d.folder("Contracts", harbour)
	d.uploaded(harbour, "price-list.pdf", "%PDF-1.4 prices")

	d.read("contents", "folder", id(harbour)).AssertOK().
		AssertJSONPath("data.volume", "files").
		AssertJSONPath("data.canWrite", true).
		AssertJSONPath("data.folderId", harbour).
		AssertJSONPath("data.path.0.name", "Suppliers").
		AssertJSONPath("data.path.1.name", "Harbour").
		AssertJSONPath("data.folders.0.name", "Contracts").
		AssertJSONPath("data.folders.0.itemCount", 0).
		AssertJSONPath("data.files.0.name", "price-list.pdf").
		AssertJSONPath("data.files.0.extension", "PDF").
		AssertJSONPath("data.files.0.isPdf", true).
		AssertJSONPath("data.files.0.width", nil).
		AssertJSONPathWhere("data.files.0.owner", func(owner string) bool { return strings.HasPrefix(owner, "Member") }).
		AssertJSONPathWhere("data.files.0.createdAt", func(at string) bool { return strings.HasSuffix(at, "+00:00") }).
		AssertJSONPath("data.view.mode", "list").
		AssertJSONPath("data.view.sortBy", "added").
		AssertJSONPath("data.view.sortDirection", "desc")
	d.read("contents", "folder", id(suppliers)).AssertJSONPath("data.folders.0.itemCount", 2)
	d.read("contents", "folder", "abc").AssertInvalid("folder")
	d.read("contents", "folder", "999999").AssertNotFound()
	d.GetJSON("/files?folder="+id(harbour)).AssertOK().AssertJSONPath("initial.contents.folderId", harbour)
}

func TestThePageCarriesEveryEndpoint(t *testing.T) {
	d := newDesk(t).asMember()
	invoices := d.folder("Invoices", 0)
	file := d.uploaded(invoices, "a.txt", "text")

	page := d.GetJSON("/files?preview=1&file="+id(file)).AssertOK().
		AssertJSONPath("pageUrl", d.address("files")).
		AssertJSONPath("initial.fileId", file).
		AssertJSONPath("initial.preview", true).
		AssertJSONPath("initial.contents.folderId", invoices).
		AssertJSONCount("initial.volumes", 3).
		AssertJSONPath("tileSize.min", 96).
		AssertJSONPath("tileSize.max", 320).
		AssertJSONPath("mayTransfer", true).
		AssertJSONPath("paneWidths.info.default", 288).
		AssertJSONPath("paneWidths.tree.default", 224).
		AssertJSONPath("preferences.tabs", []any{}).
		AssertJSONPath("endpoints.contents", d.address("filemanager.contents")).
		AssertJSONPath("endpoints.filesShow", strings.Replace(d.address("filemanager.files.show", 7), "/7", "/__ID__", 1))
	if endpoints := page.JSON[struct {
		Endpoints map[string]string `json:"endpoints"`
	}]().Endpoints; len(endpoints) != 22 {
		t.Errorf("%d endpoints", len(endpoints))
	}

	d.GetJSON("/files?folder=999999&file=999999&volume=nowhere").AssertOK().AssertJSONPath("initial.contents.folderId", nil)
}

func TestTheViewIsRememberedPerFolderAndPerUser(t *testing.T) {
	d := newDesk(t)
	first := d.asMember()
	photos := d.folder("Photos", 0)
	view := body{"volume": "files", "folder_id": photos, "mode": "grid", "tile_size": 240, "sort_by": "size", "sort_direction": "desc"}
	first.PutJSON(first.Route("filemanager.view"), view).AssertOK().AssertJSONPath("data.saved", true)
	view["tile_size"] = 200
	first.PutJSON(first.Route("filemanager.view"), view).AssertOK()

	first.read("contents", "folder", id(photos)).
		AssertJSONPath("data.view", body{"mode": "grid", "tileSize": 200, "sortBy": "size", "sortDirection": "desc"})
	first.read("contents").AssertJSONPath("data.view.mode", "list")
	d.asMember().read("contents", "folder", id(photos)).AssertJSONPath("data.view.mode", "list")
	d.AssertDatabaseCount("filemanager_view_settings", 1)

	first.PutJSON(first.Route("filemanager.view"), body{"mode": "tiles", "tile_size": 9, "sort_by": "colour", "sort_direction": "up"}).
		AssertInvalid("mode", "tile_size", "sort_by", "sort_direction")
}

func TestColumnsAndTabsAreRememberedPerUser(t *testing.T) {
	d := newDesk(t).asMember()
	invoices, gone := d.folder("Invoices", 0), d.folder("Gone", 0)
	address := d.Route("filemanager.preferences")

	d.GetJSON("/files").AssertJSONPath("preferences.infoOpen", true)
	d.PutJSON(address, body{"info_open": false}).AssertOK()
	d.PutJSON(address, body{"info_width": 420}).AssertOK()
	d.PutJSON(address, body{"tree_width": 300}).AssertOK()
	d.PutJSON(address, body{"info_open": "maybe"}).AssertInvalid("info_open")
	d.PutJSON(address, body{"info_width": 9999}).AssertInvalid("info_width")
	d.PutJSON(address, body{"tabs": []body{}, "active_tab": 0}).AssertInvalid("tabs")
	d.PutJSON(address, body{"tabs": []body{{"volume": "files"}}}).AssertInvalid("active_tab")
	d.PutJSON(address, body{"active_tab": 1, "tabs": []body{
		{"volume": "files", "folder_id": nil},
		{"volume": "files", "folder_id": invoices},
		{"volume": "files", "folder_id": gone},
		{"volume": "nowhere", "folder_id": nil},
		{"volume": "archive", "folder_id": invoices},
	}}).AssertOK()
	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{gone}}).AssertOK()

	d.GetJSON("/files").AssertJSONPath("preferences", body{
		"infoWidth": 420, "infoOpen": false, "treeWidth": 300, "activeTab": 1,
		"tabs": []body{{"volume": "files", "folderId": nil}, {"volume": "files", "folderId": invoices}},
	})
}

func TestOwnersCarryTheirPicture(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) {
		cfg.People = func(_ context.Context, ids []int64) (map[int64]filemanager.Person, error) {
			people := map[int64]filemanager.Person{}
			for _, id := range ids {
				people[id] = filemanager.Person{Name: "Marina", Avatar: "/marina.png"}
			}

			return people, nil
		}
	}).asMember()
	d.uploaded(0, "a.txt", "text")

	d.read("contents").
		AssertJSONPath("data.files.0.owner", "Marina").
		AssertJSONPath("data.files.0.ownerAvatar", "/marina.png")
}

func TestAFileKeepsNotesAndCommentsOnlyTheirAuthorDeletes(t *testing.T) {
	d := newDesk(t)
	author := d.asMember()
	file := author.uploaded(0, "contract.txt", "text")
	author.PutJSON(author.Route("filemanager.files.update", file), body{"notes": " Framework contract "}).
		AssertJSONPath("data.file.notes", "Framework contract")
	author.PostJSON(author.Route("filemanager.comments.store", file), body{"body": ""}).AssertInvalid("body")
	author.PostJSON(author.Route("filemanager.comments.store", file), body{"body": "Signed copy follows"}).
		AssertJSONPath("data.file.commentCount", 1).
		AssertJSONPath("data.file.comments.0.body", "Signed copy follows").
		AssertJSONPath("data.file.comments.0.canDelete", true)
	comment, err := db.Table("filemanager_comments").Value[int64](d.Context(), "id")
	if err != nil {
		t.Fatal(err)
	}

	other := d.asMember()
	other.DeleteJSON(other.Route("filemanager.comments.destroy", comment)).AssertForbidden()
	other.read("contents").AssertJSONPath("data.files.0.commentCount", 1)
	other.GetJSON(other.Route("filemanager.files.show", file)).AssertJSONPath("data.file.comments.0.canDelete", false)

	author.DeleteJSON(author.Route("filemanager.comments.destroy", comment)).AssertOK().AssertJSONCount("data.file.comments", 0)
	author.PutJSON(author.Route("filemanager.files.update", file), body{"notes": nil}).AssertJSONPath("data.file.notes", nil)
}

// ----- Search -----

func TestTheFolderSearchLooksThroughSubfoldersAndNotes(t *testing.T) {
	d := newDesk(t).asMember()
	suppliers := d.folder("Suppliers", 0)
	inner := d.folder("TKM", suppliers)
	d.uploaded(inner, "Current price List.txt", "x")
	d.change("files", d.uploaded(0, "framework.txt", "x"), db.Values{"notes": "price agreement"})

	d.read("search", "q", "price").AssertOK().
		AssertJSONCount("data.files", 2).
		AssertJSONPath("data.files.0.path", []string{"Suppliers", "TKM"}).
		AssertJSONPath("data.files.1.path", []string{})
	d.read("search", "q", "price", "folder", id(suppliers)).
		AssertJSONCount("data.files", 1).
		AssertJSONPath("data.files.0.parentId", inner)
	d.read("search", "q", "price tkm").AssertJSONCount("data.files", 1)
	d.read("search", "q", "tkm").AssertJSONCount("data.folders", 1).AssertJSONCount("data.files", 0)
	d.read("search", "q", "%").AssertJSONCount("data.files", 0)
	d.read("search", "q", "  ").AssertInvalid("q")
	d.read("search", "q", strings.Repeat("a", 256)).AssertInvalid("q")
}

func TestTextInsideFilesIsFoundInAGroupOfItsOwn(t *testing.T) {
	d := newDesk(t).asMember()
	d.uploaded(0, "cutter price list.txt", "cutter")
	d.uploaded(0, "offer.txt", "Offer for cutter\n  blades, Müller Martini, net price 1.750 EUR")
	long := strings.Repeat("ä ", 40) + "propeller" + strings.Repeat(" ö", 60)
	d.uploaded(0, "long.txt", long)

	d.read("search", "q", "cutter").
		AssertJSONCount("data.files", 1).
		AssertJSONPath("data.files.0.name", "cutter price list.txt").
		AssertJSONCount("data.contentFiles", 1).
		AssertJSONPath("data.contentFiles.0.snippet", "Offer for cutter blades, Müller Martini, net price 1.750 EUR")
	d.read("search", "q", "PROPELLER").AssertJSONPathWhere("data.contentFiles.0.snippet", func(text string) bool {
		return strings.HasPrefix(text, "…ä") && strings.HasSuffix(text, "ö…") && strings.Contains(text, "propeller")
	})
	d.GetJSON("/search?q=blades").
		AssertJSONPath("data.groups.0.key", "file-contents").
		AssertJSONPath("data.groups.0.label", "Inside files").
		AssertJSONPath("data.groups.0.hits.0.icon", "o-document-magnifying-glass")
}

func TestFilesAreFoundInTheGlobalSearch(t *testing.T) {
	d := newDesk(t)
	member := d.asMember()
	suppliers := d.folder("Suppliers", 0)
	file := member.uploaded(suppliers, "price-list.txt", "x")
	d.change("files", file, db.Values{"notes": "Harbour framework contract"})
	d.folderOn("archive", "Old frameworks", 0)

	member.GetJSON("/search?q=framework").
		AssertJSONPath("data.groups.0.key", "files").
		AssertJSONPath("data.groups.0.hits.0.title", "Old frameworks").
		AssertJSONPath("data.groups.0.hits.0.subtitle", "Archive").
		AssertJSONPath("data.groups.0.hits.0.icon", "o-folder").
		AssertJSONPath("data.groups.0.hits.1.title", "price-list.txt").
		AssertJSONPath("data.groups.0.hits.1.subtitle", "Files › Suppliers").
		AssertJSONPathWhere("data.groups.0.hits.1.url", func(link string) bool {
			parsed, err := url.Parse(link)

			return err == nil && parsed.Path == "/files" && parsed.Query().Get("file") == id(file) && parsed.Query().Get("preview") == "1"
		})
	d.as("Guest").GetJSON("/search?q=framework").AssertJSONCount("data.groups.0.hits", 1)
	d.as("Outsider").GetJSON("/search?q=framework").AssertJSONCount("data.groups", 0)
}

// ----- What files tell about themselves -----

func TestTextIsReadFromOfficeFiles(t *testing.T) {
	d := newDesk(t).asMember()
	d.upload(nil,
		webtest.File{Name: "offer.docx", Content: zipped(t, "word/document.xml", "<w:p><w:t>Gripper shaft</w:t></w:p><w:p><w:t>Tide &amp; Sons</w:t></w:p>")},
		webtest.File{Name: "stock.xlsx", Content: zipped(t,
			"xl/worksheets/sheet10.xml", "<c><v>10</v></c>",
			"xl/worksheets/sheet2.xml", "<c><v>4711</v></c>",
			"xl/sharedStrings.xml", "<si><t>Blanket 1050</t></si>",
			"xl/styles.xml", "<x>ignored</x>")},
		webtest.File{Name: "broken.docx", Content: []byte("no archive")},
	).AssertOK()

	d.AssertDatabaseHas("filemanager_file_contents", db.Values{"file_id": d.idOf("files", "offer.docx"), "text": "Gripper shaft Tide & Sons"})
	d.AssertDatabaseHas("filemanager_file_contents", db.Values{"file_id": d.idOf("files", "stock.xlsx"), "text": "Blanket 1050 4711 10"})
	d.AssertDatabaseCount("filemanager_file_contents", 2)
}

func TestScannedFilesAreReadByTextRecognition(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) { cfg.OCRLanguages = "deu+eng" }).asMember()
	d.processes.
		Respond("which tesseract", processtest.Result{Output: "/usr/bin/tesseract\n"}).
		Respond("tesseract * stdout -l deu+eng", processtest.Result{Output: "Delivery note 88231\n"})

	d.upload(nil, webtest.FakeImage("", "scan.png", 40, 30)).AssertOK()

	d.AssertDatabaseHas("filemanager_file_contents", db.Values{"file_id": d.lastFile(), "text": "Delivery note 88231"})
}

func TestAPhotoRecordsSizeDateAndCameraAndGetsAThumbnail(t *testing.T) {
	photo, err := os.ReadFile("../internal/picture/testdata/camera.jpg")
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t).asMember()
	d.upload(nil, webtest.File{Name: "holiday.jpg", Content: photo}, webtest.FakeImage("", "plain.png", 1200, 800)).AssertOK()

	d.read("contents").
		AssertJSONPath("data.files.0.takenAt", "2026-10-12T14:03:22+02:00").
		AssertJSONPath("data.files.0.camera", "Canon EOS R6").
		AssertJSONPath("data.files.0.width", 64).
		AssertJSONPath("data.files.0.isImage", true).
		AssertJSONPath("data.files.1.width", 1200).
		AssertJSONPath("data.files.1.height", 800).
		AssertJSONPath("data.files.1.takenAt", nil)
	d.Get(d.Route("filemanager.files.thumbnail", d.lastFile())).AssertOK().
		AssertHeader("Cache-Control", "private, max-age=604800").
		AssertHeaderContains("Content-Type", "image/")
	d.Get(d.Route("filemanager.files.thumbnail", d.uploaded(0, "a.txt", "text"))).AssertNotFound()
}

func TestWebPAndTIFFPicturesGetAThumbnail(t *testing.T) {
	d := newDesk(t).asMember()
	for _, name := range []string{"upright.webp", "upright.tiff"} {
		photo, err := os.ReadFile("../internal/picture/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		d.upload(nil, webtest.File{Name: name, Content: photo}).AssertOK()

		d.AssertDatabaseHas("filemanager_files", db.Values{"id": d.lastFile(), "width": 40, "height": 120})
		d.Get(d.Route("filemanager.files.thumbnail", d.lastFile())).AssertOK().AssertHeader("Content-Type", "image/jpeg")
	}
}

func TestHEICPhotosAreReadWithHeifConvert(t *testing.T) {
	program, err := exec.LookPath("heif-convert")
	if err != nil {
		t.Skip("heif-convert is not installed")
	}
	photo, err := os.ReadFile("../internal/picture/testdata/upright.heic")
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t).asMember()
	d.processes.Respond("heif-convert *", processtest.AnswerFunc(func(command *process.Command) processtest.Answer {
		if printed, err := exec.Command(program, command.Args...).CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, printed)
		}

		return processtest.Result{}
	}))

	d.upload(nil, webtest.File{Name: "holiday.heic", Content: photo}).AssertOK()

	file := d.lastFile()
	d.read("contents").
		AssertJSONPath("data.files.0.width", 40).
		AssertJSONPath("data.files.0.height", 120).
		AssertJSONPath("data.files.0.takenAt", "2026-10-12T14:03:22+02:00").
		AssertJSONPath("data.files.0.camera", "Apple iPhone 17")
	d.Get(d.Route("filemanager.files.thumbnail", file)).AssertOK().AssertHeader("Content-Type", "image/jpeg")

	d.change("files", file, db.Values{"width": nil, "camera": nil})
	d.Command("cape:files-measure-images").AssertSuccessful().AssertErrorOutputContains("Measured 1 images")
	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "width": 40, "camera": "Apple iPhone 17"})
}

func TestHEICPhotosWithSeveralPicturesShowTheFirst(t *testing.T) {
	photo, err := os.ReadFile("../internal/picture/testdata/upright.heic")
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t).asMember()
	d.processes.Respond("heif-convert *", processtest.AnswerFunc(func(command *process.Command) processtest.Answer {
		target := strings.TrimSuffix(command.Args[len(command.Args)-1], ".jpg")
		for number, name := range []string{"camera.jpg", "upright.webp"} {
			content, err := os.ReadFile("../internal/picture/testdata/" + name)
			if err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(fmt.Sprintf("%s-%d.jpg", target, number+1), content, 0o600); err != nil {
				t.Error(err)
			}
		}

		return processtest.Result{}
	}))

	d.upload(nil, webtest.File{Name: "burst.heic", Content: photo}).AssertOK()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": d.lastFile(), "width": 64, "camera": "Canon EOS R6"})
}

func TestHEICPhotosAreKeptWithoutHeifConvert(t *testing.T) {
	photo, err := os.ReadFile("../internal/picture/testdata/upright.heic")
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t).asMember()
	d.processes.Respond("heif-convert *", processtest.FailedToStart(exec.ErrNotFound))

	d.upload(nil, webtest.File{Name: "holiday.heic", Content: photo}).AssertOK()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": d.lastFile(), "mime_type": "image/heic", "width": nil, "thumbnail_path": nil})
}

func TestThumbnailsMadeByLaravelPHPAreStillShown(t *testing.T) {
	d := newDesk(t).asMember()
	file := d.uploaded(0, "photo.txt", "text")
	d.put("filemanager", map[string]string{".laravel-islands-filemanager/thumbnails/aa/bb/old.webp": "webp"})
	d.change("files", file, db.Values{"thumbnail_path": ".laravel-islands-filemanager/thumbnails/aa/bb/old.webp"})

	d.Get(d.Route("filemanager.files.thumbnail", file)).AssertOK().AssertHeader("Content-Type", "image/webp")
}
