package filemanager_test

import (
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/processtest"
	"go.laravel.com/webtest"

	"github.com/cape-ui/laravel-go/filemanager"
)

func TestTextOfStoredFilesIsReadLater(t *testing.T) {
	d := newDesk(t).asMember()
	file := d.uploaded(0, "offer.txt", "cutter blades")
	d.uploaded(0, "data.bin", "\x00\x01\x02")
	if _, err := db.Table("filemanager_file_contents").Delete(d.Context()); err != nil {
		t.Fatal(err)
	}

	d.Command("cape:files-extract-text").AssertSuccessful().AssertErrorOutputContains("from 1 files")
	d.AssertDatabaseHas("filemanager_file_contents", db.Values{"file_id": file, "text": "cutter blades"})
	d.Command("cape:files-extract-text").AssertSuccessful().AssertErrorOutputContains("from 0 files")
	d.Command("cape:files-extract-text --all").AssertSuccessful().AssertErrorOutputContains("from 1 files")
}

func TestStoredPicturesAreMeasuredLater(t *testing.T) {
	photo, err := os.ReadFile("../internal/picture/testdata/camera.jpg")
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t).asMember()
	d.upload(nil, webtest.File{Name: "holiday.jpg", Content: photo}).AssertOK()
	file := d.lastFile()
	d.change("files", file, db.Values{"width": nil, "height": nil, "camera": nil})

	d.Command("cape:files-measure-images").AssertSuccessful().AssertErrorOutputContains("Measured 1 images")

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "width": 64, "camera": "Canon EOS R6"})
}

func TestScannedPDFsAreReadPageByPage(t *testing.T) {
	d := newDesk(t).asMember()
	d.processes.
		Respond("which tesseract", processtest.Result{Output: "/usr/bin/tesseract\n"}).
		Respond("pdftotext *", processtest.Result{Output: "Page 1\f"})

	document := d.uploaded(0, "scan.pdf", "%PDF-1.7 scan")

	d.AssertDatabaseHas("filemanager_file_contents", db.Values{"file_id": document, "text": "Page 1"})
	d.processes.AssertRanWhere(func(command *process.Command) bool {
		return strings.HasPrefix(command.String(), "pdftoppm -r 150 -gray -png -l 10 ")
	})
}

func TestARealFolderDeletedOutsideDisappearsWithEverythingInside(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{
		"Projects/Customer/Drafts/draft.txt": "draft",
		"Projects/Customer/offer.txt":        "offer",
		"Projects/notes.txt":                 "notes",
	})
	d.Command("cape:files-scan shared").AssertSuccessful()
	d.AssertDatabaseCount("filemanager_files", 3)

	if err := d.Disk("shared").DeleteDirectory(d.Context(), "Projects/Customer"); err != nil {
		t.Fatal(err)
	}
	d.read("contents", "volume", "shared").AssertJSONCount("data.folders", 0).AssertJSONCount("data.files", 1)

	d.AssertDatabaseCount("filemanager_folders", 0)
	d.AssertDatabaseCount("filemanager_files", 1)
	d.AssertDatabaseCount("filemanager_file_contents", 1)
}

func TestAFolderTreeMovesOntoARealFolderAndBack(t *testing.T) {
	d := newDesk(t).asMember()
	customer := d.folder("Customer: A/B", 0)
	drafts := d.folder("Drafts", customer)
	d.uploaded(customer, "offer.txt", "offer")
	d.uploaded(drafts, "draft.txt", "draft")
	move := d.Route("filemanager.items.move")

	d.PutJSON(move, body{"folders": []int64{customer}, "target_volume": "shared"}).AssertOK()
	equal(t, d.onDisk("shared"), []string{"Projects/Customer: A-B/Drafts/draft.txt", "Projects/Customer: A-B/offer.txt"})
	equal(t, d.onDisk("filemanager"), nil)
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": drafts, "disk_path": "Projects/Customer: A-B/Drafts", "volume": "shared"})
	d.Command("cape:files-scan shared").AssertSuccessful()
	d.AssertDatabaseCount("filemanager_files", 2)

	d.PutJSON(move, body{"folders": []int64{customer}, "target_volume": "files"}).AssertOK()
	equal(t, d.onDisk("shared"), nil)
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": drafts, "disk_path": nil, "volume": "files", "parent_id": customer})
	d.Disk("filemanager").AssertContents(d.value[string]("files", d.idOf("files", "draft.txt"), "path"), "draft")
}

func TestAFileFromATrashedRealFolderComesBackBesideIt(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Projects/Customer/offer.txt": "offer", "Projects/offer.txt": "other offer"})
	d.Command("cape:files-scan shared").AssertSuccessful()
	customer := d.idOf("folders", "Customer")
	file, err := db.Table("filemanager_files").WhereEq("folder_id", customer).Value[int64](d.Context(), "id")
	if err != nil {
		t.Fatal(err)
	}
	destroy := d.Route("filemanager.items.destroy")
	d.DeleteJSON(destroy, body{"files": []int64{file}}).AssertOK()
	d.DeleteJSON(destroy, body{"folders": []int64{customer}}).AssertOK()
	d.read("trash.index", "volume", "shared").AssertJSONCount("data.entries", 2)

	d.PostJSON(d.Route("filemanager.trash.restore"), body{"files": []int64{file}}).AssertOK()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "folder_id": nil, "name": "offer 2.txt", "path": "Projects/offer 2.txt"})
	d.Disk("shared").AssertContents("Projects/offer 2.txt", "offer").AssertContents("Projects/offer.txt", "other offer")
}

func TestFilesOfARemovedVolumeAreLeftAlone(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) { cfg.TrashDays = 0 }).asMember()
	folder := d.folderOn("gone", "Old", 0)

	d.read("contents", "volume", "gone").AssertNotFound()
	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{folder}}).AssertNotFound()
	d.Command("cape:files-purge-trash").AssertSuccessful().AssertErrorOutputContains("until it is emptied")
	d.read("trash.index").AssertJSONPath("data.retentionDays", nil)
}
