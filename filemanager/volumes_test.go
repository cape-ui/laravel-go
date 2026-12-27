package filemanager_test

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/webtest"

	"github.com/cape-ui/laravel-go/filemanager"
)

func TestEveryVolumeHasItsOwnTreeAndMayBeHidden(t *testing.T) {
	d := newDesk(t).asMember()
	d.folder("Invoices", 0)
	d.folderOn("archive", "Old contracts", 0)

	d.read("folders.index").
		AssertJSONPath("data.volumes.0.key", "files").
		AssertJSONPath("data.volumes.0.folders.0.name", "Invoices").
		AssertJSONPath("data.volumes.1.key", "archive").
		AssertJSONPath("data.volumes.1.folders.0.name", "Old contracts")
	d.read("contents", "volume", "archive").
		AssertJSONPath("data.volume", "archive").
		AssertJSONCount("data.folders", 1).
		AssertJSONPath("data.folders.0.name", "Old contracts")

	guest := d.as("Guest")
	guest.read("folders.index").AssertJSONCount("data.volumes", 2).AssertJSONPath("data.volumes.1.key", "shared")
	guest.read("contents", "volume", "archive").AssertNotFound()
}

func TestThumbnailAndTextFollowAFileToAnotherVolume(t *testing.T) {
	d := newDesk(t).asMember()
	d.upload(nil, webtest.FakeImage("", "machine.png", 800, 600)).AssertOK()
	file := d.lastFile()
	oldPath, oldThumbnail := d.value[string]("files", file, "path"), d.value[string]("files", file, "thumbnail_path")
	d.Disk("filemanager").AssertExists(oldPath).AssertExists(oldThumbnail)

	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}, "target_volume": "archive"}).AssertOK()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "volume": "archive"})
	d.Disk("archive").AssertExists(d.value[string]("files", file, "path")).AssertExists(d.value[string]("files", file, "thumbnail_path"))
	d.Disk("filemanager").AssertMissing(oldPath).AssertMissing(oldThumbnail)
	d.Get(d.Route("filemanager.files.content", file)).AssertOK()
	d.Get(d.Route("filemanager.files.thumbnail", file)).AssertOK()
}

func TestCopiesTakeNotesCommentsAndPreviewsAlong(t *testing.T) {
	d := newDesk(t).asMember()
	contracts := d.folder("Contracts", 0)
	d.upload(url.Values{"folder_id": {id(contracts)}}, webtest.FakeImage("", "scan.png", 400, 300)).AssertOK()
	original := d.lastFile()
	d.PutJSON(d.Route("filemanager.files.update", original), body{"notes": "Signed"}).AssertOK()
	d.PostJSON(d.Route("filemanager.comments.store", original), body{"body": "Checked"}).AssertOK()
	copyItems := d.Route("filemanager.items.copy")

	d.PostJSON(copyItems, body{"folders": []int64{contracts}, "target_volume": "files"}).AssertOK()
	d.PostJSON(copyItems, body{"files": []int64{original}, "target_volume": "archive"}).AssertOK()

	equal(t, d.names("folders", "files"), []string{"Contracts", "Contracts 2"})
	d.AssertDatabaseCount("filemanager_files", 3)
	archived := d.lastFile()
	d.AssertDatabaseHas("filemanager_files", db.Values{"id": archived, "volume": "archive", "notes": "Signed", "width": 400})
	d.AssertDatabaseHas("filemanager_comments", db.Values{"file_id": archived, "body": "Checked"})
	d.Disk("archive").AssertExists(d.value[string]("files", archived, "path")).AssertExists(d.value[string]("files", archived, "thumbnail_path"))
	d.Disk("filemanager").AssertExists(d.value[string]("files", original, "path"))

	d.PostJSON(copyItems, body{"folders": []int64{contracts}, "target_volume": "files", "target_id": contracts}).AssertInvalid("target_id")
}

func TestADirectVolumeShowsAndChangesTheRealFolders(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{
		"Projects/Customer A/offer.pdf": "offer",
		"Projects/Customer A/.DS_Store": "hidden",
		"Elsewhere/secret.pdf":          "outside the root",
	})
	d.read("contents", "volume", "shared").AssertJSONCount("data.folders", 1).AssertJSONPath("data.folders.0.name", "Customer A")
	customer := d.idOf("folders", "Customer A")
	d.read("contents", "volume", "shared", "folder", id(customer)).
		AssertJSONCount("data.files", 1).
		AssertJSONPath("data.files.0.name", "offer.pdf")
	offer := d.idOf("files", "offer.pdf")

	d.upload(url.Values{"volume": {"shared"}, "folder_id": {id(customer)}}, webtest.File{Name: "offer.pdf", Content: []byte("second offer")}).AssertOK()
	d.Disk("shared").AssertContents("Projects/Customer A/offer 2.pdf", "second offer").AssertContents("Projects/Customer A/offer.pdf", "offer")

	d.PutJSON(d.Route("filemanager.files.update", offer), body{"name": "Angebot.pdf"}).AssertOK()
	d.PutJSON(d.Route("filemanager.folders.rename", customer), body{"name": "Kunde A"}).AssertOK()
	equal(t, d.onDisk("shared"), []string{"Elsewhere/secret.pdf", "Projects/Kunde A/.DS_Store", "Projects/Kunde A/Angebot.pdf", "Projects/Kunde A/offer 2.pdf"})
	equal(t, []string{d.value[string]("files", offer, "path")}, []string{"Projects/Kunde A/Angebot.pdf"})

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"files": []int64{offer}}).AssertOK()
	d.DeleteJSON(d.Route("filemanager.trash.purge"), body{"volume": "shared", "files": []int64{offer}}).AssertOK().AssertJSONPath("data.deleted", 1)
	equal(t, d.onDisk("shared"), []string{"Elsewhere/secret.pdf", "Projects/Kunde A/.DS_Store", "Projects/Kunde A/offer 2.pdf"})
}

func TestChangesMadeOutsideArePickedUp(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Projects/Invoices/2026-001.pdf": "invoice", "Projects/Invoices/2026-002.pdf": "other invoice"})
	d.Command("cape:files-scan shared").AssertSuccessful()
	invoice := d.idOf("files", "2026-001.pdf")
	d.PutJSON(d.Route("filemanager.files.update", invoice), body{"notes": "Paid"}).AssertOK()

	disk := d.Disk("shared")
	if err := disk.Move(d.Context(), "Projects/Invoices/2026-001.pdf", "Projects/Invoices/Paid invoice.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := disk.Delete(d.Context(), "Projects/Invoices/2026-002.pdf"); err != nil {
		t.Fatal(err)
	}
	d.put("shared", map[string]string{"Projects/Invoices/2026-003.pdf": "new invoice"})
	d.Command("cape:files-scan").AssertSuccessful()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": invoice, "name": "Paid invoice.pdf", "notes": "Paid"})
	equal(t, d.names("files", "shared"), []string{"2026-003.pdf", "Paid invoice.pdf"})
	d.Command("cape:files-scan files").AssertFailed()
}

func TestTheEstimateCountsWhatHasToBeCopied(t *testing.T) {
	d := newDesk(t).asMember()
	folder := d.folder("Big", 0)
	d.uploaded(folder, "a.pdf", "12345")
	d.uploaded(folder, "b.pdf", "123")
	estimate := d.Route("filemanager.items.estimate")

	d.PostJSON(estimate, body{"action": "copy", "folders": []int64{folder}, "target_volume": "archive"}).
		AssertJSONPath("data.files", 2).AssertJSONPath("data.bytes", 8).AssertJSONPath("data.remote", false)
	d.PostJSON(estimate, body{"action": "move", "folders": []int64{folder}, "target_volume": "files"}).AssertJSONPath("data.files", 0)
	d.PostJSON(estimate, body{"action": "burn", "folders": []int64{folder}}).AssertInvalid("action")
}

func TestARealFolderTakesAlongFilesNobodyHasSeenYet(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{
		"Projects/Customer A/offer.pdf":                  "offer",
		"Projects/Customer A/Drawings/drawing-1.txt":     "drawing",
		"Projects/Customer A/Drawings/Old/drawing-0.txt": "old drawing",
	})
	d.read("contents", "volume", "shared").AssertOK()
	customer := d.idOf("folders", "Customer A")
	d.PostJSON(d.Route("filemanager.items.estimate"), body{"action": "rename", "folders": []int64{customer}}).AssertJSONPath("data.files", 3)

	d.PutJSON(d.Route("filemanager.folders.rename", customer), body{"name": "Kunde A"}).AssertOK()
	equal(t, d.onDisk("shared"), []string{"Projects/Kunde A/Drawings/Old/drawing-0.txt", "Projects/Kunde A/Drawings/drawing-1.txt", "Projects/Kunde A/offer.pdf"})

	d.PutJSON(d.Route("filemanager.items.move"), body{"folders": []int64{customer}, "target_volume": "files"}).AssertOK()
	equal(t, d.names("files", "files"), []string{"drawing-0.txt", "drawing-1.txt", "offer.pdf"})
	equal(t, d.onDisk("shared"), nil)
	for name, content := range map[string]string{"drawing-0.txt": "old drawing", "drawing-1.txt": "drawing", "offer.pdf": "offer"} {
		d.Disk("filemanager").AssertContents(d.value[string]("files", d.idOf("files", name), "path"), content)
	}

	if err := d.Disk("shared").MakeDirectory(d.Context(), "Projects/Taken"); err != nil {
		t.Fatal(err)
	}
	d.PostJSON(d.Route("filemanager.folders.store"), body{"volume": "shared", "name": "Taken"}).AssertInvalid("name")
}

func TestFilesOfTheSameTypeKeepTheirOwnContentAcrossVolumes(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Projects/a.txt": "first", "Projects/b.txt": "second"})
	d.read("contents", "volume", "shared").AssertJSONCount("data.files", 2)
	first, second := d.idOf("files", "a.txt"), d.idOf("files", "b.txt")

	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{first, second}, "target_volume": "files"}).AssertOK()

	d.Disk("filemanager").
		AssertContents(d.value[string]("files", first, "path"), "first").
		AssertContents(d.value[string]("files", second, "path"), "second")
	equal(t, d.onDisk("shared"), nil)

	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{first, second}, "target_volume": "shared"}).AssertOK()
	equal(t, d.onDisk("shared"), []string{"Projects/a.txt", "Projects/b.txt"})
	equal(t, d.onDisk("filemanager"), nil)
}

func TestVolumesMayShareADisk(t *testing.T) {
	d := newDesk(t, func(cfg *filemanager.Config) {
		cfg.Volumes = []filemanager.Volume{{Key: "files", Name: "Files", Disk: "filemanager"}, {Key: "second", Name: "Second", Disk: "filemanager"}}
	}).asMember()
	file := d.uploaded(0, "offer.txt", "offer")

	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}, "target_volume": "second"}).AssertOK()

	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "volume": "second"})
	d.Disk("filemanager").AssertContents(d.value[string]("files", file, "path"), "offer")
}

func TestTheTrashOfADirectVolumeLeavesFilesInPlace(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{
		"Projects/Customer A/offer.pdf":        "offer",
		"Projects/Customer A/Drafts/draft.pdf": "draft",
		"Projects/notes.txt":                   "notes",
	})
	d.Command("cape:files-scan shared").AssertSuccessful()
	customer, notes := d.idOf("folders", "Customer A"), d.idOf("files", "notes.txt")
	d.PutJSON(d.Route("filemanager.files.update", notes), body{"notes": "Keep"}).AssertOK()

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{customer}, "files": []int64{notes}}).AssertOK()
	d.Command("cape:files-scan shared").AssertSuccessful()
	equal(t, d.onDisk("shared"), []string{"Projects/Customer A/Drafts/draft.pdf", "Projects/Customer A/offer.pdf", "Projects/notes.txt"})
	d.read("contents", "volume", "shared").AssertJSONCount("data.folders", 0).AssertJSONCount("data.files", 0)

	d.upload(url.Values{"volume": {"shared"}}, webtest.File{Name: "notes.txt", Content: []byte("new notes")}).AssertOK()
	d.Disk("shared").AssertContents("Projects/notes 2.txt", "new notes")
	d.PostJSON(d.Route("filemanager.folders.store"), body{"volume": "shared", "name": "Customer A"}).AssertInvalid("name")

	d.PostJSON(d.Route("filemanager.trash.restore"), body{"volume": "shared", "folders": []int64{customer}, "files": []int64{notes}}).AssertOK()
	d.AssertDatabaseHas("filemanager_files", db.Values{"id": notes, "path": "Projects/notes.txt", "notes": "Keep"})
	equal(t, d.names("files", "shared"), []string{"draft.pdf", "notes 2.txt", "notes.txt", "offer.pdf"})

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{customer}}).AssertOK()
	d.put("shared", map[string]string{"Projects/Customer A/added outside.pdf": "outside"})
	d.DeleteJSON(d.Route("filemanager.trash.purge"), body{"volume": "shared", "folders": []int64{customer}}).AssertOK()
	equal(t, d.onDisk("shared"), []string{"Projects/Customer A/added outside.pdf", "Projects/notes 2.txt", "Projects/notes.txt"})
	d.AssertDatabaseMissing("filemanager_folders", db.Values{"id": customer})
}

func TestALinkOutOfTheDiskIsNeverFollowed(t *testing.T) {
	d := newDesk(t).asMember()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.put("shared", map[string]string{"Projects/offer.txt": "offer"})
	root, err := d.Disk("shared").Path(d.Context(), "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "folder link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "file link.txt")); err != nil {
		t.Fatal(err)
	}

	d.read("contents", "volume", "shared").AssertOK().AssertJSONCount("data.files", 1).AssertJSONCount("data.folders", 0)
	d.Command("cape:files-scan shared").AssertSuccessful()
	d.AssertDatabaseCount("filemanager_files", 1)
}

func TestFilesThatShareAPathOrDirectoryLeaveEachOtherAlone(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("filemanager", map[string]string{"Projects/original.txt": "text", "Projects/original.csv": "table"})
	first, second, table := d.uploaded(0, "a.txt", "x"), d.uploaded(0, "b.txt", "x"), d.uploaded(0, "c.csv", "x")
	for file, path := range map[int64]string{first: "Projects/original.txt", second: "Projects/original.txt", table: "Projects/original.csv"} {
		if err := d.Disk("filemanager").Delete(d.Context(), d.value[string]("files", file, "path")); err != nil {
			t.Fatal(err)
		}
		d.change("files", file, db.Values{"path": path})
	}

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"files": []int64{first}}).AssertOK()
	d.DeleteJSON(d.Route("filemanager.trash.purge"), body{"files": []int64{first}}).AssertOK()
	d.Disk("filemanager").AssertContents("Projects/original.txt", "text")

	d.change("files", table, db.Values{"path": "Projects/original.txt"})
	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{table}, "target_volume": "archive"}).AssertOK()
	d.Disk("filemanager").AssertContents("Projects/original.txt", "text").AssertContents("Projects/original.csv", "table")
	d.Disk("archive").AssertContents(d.value[string]("files", table, "path"), "text")
}

func TestAFolderAndAFileInsideItMoveTogether(t *testing.T) {
	d := newDesk(t).asMember()
	d.put("shared", map[string]string{"Projects/Customer/offer.txt": "offer"})
	d.Command("cape:files-scan shared").AssertSuccessful()
	customer, offer := d.idOf("folders", "Customer"), d.idOf("files", "offer.txt")
	items := body{"folders": []int64{customer}, "files": []int64{offer}}

	for _, volume := range []string{"files", "shared"} {
		d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{offer}, "target_volume": d.value[string]("folders", customer, "volume"), "target_id": customer}).AssertOK()
		items["target_volume"] = volume
		d.PutJSON(d.Route("filemanager.items.move"), items).AssertOK()
		d.AssertDatabaseHas("filemanager_files", db.Values{"name": "offer.txt", "volume": volume, "folder_id": nil})
	}

	equal(t, d.onDisk("shared"), []string{"Projects/offer.txt"})
	equal(t, d.onDisk("filemanager"), nil)
}
