package filemanager_test

import (
	"archive/zip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/webtest"
)

func TestFolderNamesAreUniqueAndNewFoldersGetAFreeName(t *testing.T) {
	d := newDesk(t).asMember()
	store := d.Route("filemanager.folders.store")
	d.PostJSON(store, body{"name": " Invoices "}).AssertOK().AssertJSONPath("data.folder.name", "Invoices")

	d.PostJSON(store, body{"name": "Invoices"}).AssertInvalidMessage("name", "already exists")
	d.PostJSON(store, body{}).AssertJSONPath("data.folder.name", "New folder")
	d.PostJSON(store, body{}).AssertJSONPath("data.folder.name", "New folder 2")

	rename := d.Route("filemanager.folders.rename", d.idOf("folders", "New folder"))
	d.PutJSON(rename, body{"name": "Invoices"}).AssertInvalid("name")
	d.PutJSON(rename, body{"name": ""}).AssertInvalid("name")
	d.PutJSON(rename, body{"name": "New folder"}).AssertOK()
	d.PutJSON(rename, body{"name": "Contracts"}).AssertOK().AssertJSONPath("data.folder.name", "Contracts")
	equal(t, d.names("folders", "files"), []string{"Contracts", "Invoices", "New folder 2"})
}

func TestItemsMoveTogetherButAFolderNeverIntoItself(t *testing.T) {
	d := newDesk(t).asMember()
	parent := d.folder("Parent", 0)
	child := d.folder("Child", parent)
	other := d.folder("Other", 0)
	file := d.uploaded(0, "offer.pdf", "offer")
	move := d.Route("filemanager.items.move")

	d.PutJSON(move, body{"folders": []int64{parent}, "target_id": child}).AssertInvalid("target_id")
	d.PutJSON(move, body{"folders": []int64{parent}, "target_id": parent}).AssertInvalid("target_id")
	d.PostJSON(d.Route("filemanager.items.copy"), body{"folders": []int64{parent}, "target_id": child}).AssertInvalid("target_id")
	d.PutJSON(move, body{"target_id": other}).AssertNotFound()
	d.PutJSON(move, body{"folders": []int64{parent}, "files": []int64{file}, "target_id": other}).AssertOK().
		AssertJSONPath("data.moved", 2).
		AssertJSONPath("data.origins", []any{
			body{"type": "folder", "id": parent, "volume": "files", "folderId": nil},
			body{"type": "file", "id": file, "volume": "files", "folderId": nil},
		})

	equal(t, []int64{d.value[int64]("folders", parent, "parent_id"), d.value[int64]("files", file, "folder_id")}, []int64{other, other})
}

func TestAMoveThatFailsHalfwayChangesNothing(t *testing.T) {
	d := newDesk(t).asMember()
	first, second := d.folder("A first", 0), d.folder("B second", 0)
	target := d.folder("Target", 0)
	d.folder("B second", target)

	d.PutJSON(d.Route("filemanager.items.move"), body{"folders": []int64{first, second}, "target_id": target}).AssertInvalid("name")

	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": first, "parent_id": nil})
}

func TestSelectedItemsMoveIntoANewFolderBesideThem(t *testing.T) {
	d := newDesk(t).asMember()
	suppliers := d.folder("Suppliers", 0)
	harbour := d.folder("Harbour", suppliers)
	file := d.uploaded(suppliers, "price-list.pdf", "prices")

	d.PostJSON(d.Route("filemanager.folders.store-with-items"), body{"folders": []int64{harbour}, "files": []int64{file}, "parent_id": suppliers}).
		AssertOK().
		AssertJSONPath("data.folder.name", "New folder with items").
		AssertJSONPath("data.folder.itemCount", 2)

	made := d.idOf("folders", "New folder with items")
	equal(t, []int64{d.value[int64]("folders", made, "parent_id"), d.value[int64]("folders", harbour, "parent_id"), d.value[int64]("files", file, "folder_id")}, []int64{suppliers, made, made})
}

func TestMovingNamesTheOriginsAndCopyingTheCopies(t *testing.T) {
	d := newDesk(t).asMember()
	from, to := d.folder("From", 0), d.folder("To", 0)
	file := d.uploaded(from, "offer.pdf", "offer")

	d.PutJSON(d.Route("filemanager.items.move"), body{"files": []int64{file}, "target_id": to}).
		AssertJSONPath("data.origins.0", body{"type": "file", "id": file, "volume": "files", "folderId": from})
	d.PostJSON(d.Route("filemanager.items.copy"), body{"files": []int64{file}, "target_id": from}).
		AssertJSONPath("data.copied", 1).
		AssertJSONPath("data.copies.folders", []any{}).
		AssertJSONPath("data.copies.files", []any{d.lastFile()})

	equal(t, []int64{d.value[int64]("files", d.lastFile(), "folder_id")}, []int64{from})
}

func TestDeletedFoldersGoToTheTrashAndComeBackOrGoForGood(t *testing.T) {
	d := newDesk(t).asMember()
	parent := d.folder("Parent", 0)
	child := d.folder("Child", parent)
	file := d.uploaded(child, "offer.pdf", "offer")
	stored := d.value[string]("files", file, "path")

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{parent, child}}).AssertOK().AssertJSONPath("data.trashed", 2)
	equal(t, append(d.names("folders", "files"), d.names("files", "files")...), nil)
	d.Disk("filemanager").AssertExists(stored)
	d.GetJSON(d.Route("filemanager.files.show", file)).AssertNotFound()
	d.GetJSON(d.Route("filemanager.files.content", file)).AssertNotFound()
	d.read("trash.index").AssertOK().
		AssertJSONCount("data.entries", 1).
		AssertJSONPath("data.entries.0.name", "Parent").
		AssertJSONPath("data.entries.0.originalPath", []any{"Files"}).
		AssertJSONPath("data.retentionDays", 30)
	d.read("folders.index").AssertJSONPath("data.volumes.0.trashCount", 1)

	d.PostJSON(d.Route("filemanager.trash.restore"), body{"folders": []int64{parent}}).AssertOK().AssertJSONPath("data.restored", 1)
	equal(t, d.names("folders", "files"), []string{"Child", "Parent"})
	equal(t, []int64{d.value[int64]("files", file, "folder_id")}, []int64{child})

	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{parent}}).AssertOK()
	d.DeleteJSON(d.Route("filemanager.trash.empty")).AssertOK().AssertJSONPath("data.deleted", 1)
	d.AssertDatabaseCount("filemanager_folders", 0)
	d.AssertDatabaseCount("filemanager_files", 0)
	equal(t, d.onDisk("filemanager"), nil)
}

func TestARestoredItemFindsAPlaceWhenItsOwnIsGone(t *testing.T) {
	d := newDesk(t).asMember()
	parent := d.folder("Parent", 0)
	child := d.folder("Child", parent)
	file := d.uploaded(parent, "offer.pdf", "offer")
	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{child}, "files": []int64{file}}).AssertOK()
	d.DeleteJSON(d.Route("filemanager.items.destroy"), body{"folders": []int64{parent}}).AssertOK()
	d.folder("Child", 0)

	d.PostJSON(d.Route("filemanager.trash.restore"), body{"folders": []int64{child}, "files": []int64{file}}).AssertOK()

	equal(t, d.names("folders", "files"), []string{"Child", "Child 2"})
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": child, "parent_id": nil})
	d.AssertDatabaseHas("filemanager_files", db.Values{"id": file, "folder_id": nil, "deleted_at": nil})
}

func TestTheTrashIsEmptiedAfterTheConfiguredDays(t *testing.T) {
	d := newDesk(t).asMember()
	old, recent := d.folder("Old", 0), d.folder("Recent", 0)
	destroy := d.Route("filemanager.items.destroy")
	d.DeleteJSON(destroy, body{"folders": []int64{old}}).AssertOK()
	d.Travel(20 * 24 * time.Hour)
	d.DeleteJSON(destroy, body{"folders": []int64{recent}}).AssertOK()
	d.Travel(11 * 24 * time.Hour)

	d.Command("cape:files-purge-trash").AssertSuccessful()

	d.AssertDatabaseCount("filemanager_folders", 1)
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": recent})
}

func TestSelectedItemsDownloadAsOneZIP(t *testing.T) {
	d := newDesk(t).asMember()
	contracts := d.folder("Contracts", 0)
	d.folder("Signed", contracts)
	d.uploaded(contracts, "frame.pdf", "inside")
	loose := d.uploaded(0, "frame.pdf", "loose")
	again := d.uploaded(0, "frame.pdf", "again")

	res := d.Get(d.Route("filemanager.items.zip") + "?" + url.Values{"folders[]": {id(contracts)}, "files[]": {id(loose), id(again)}}.Encode())
	res.AssertOK().AssertDownload("Files.zip")
	equal(t, entriesOf(t, res), []string{"Contracts/", "Contracts/Signed/", "Contracts/frame.pdf=inside", "frame 2.pdf=again", "frame.pdf=loose"})

	d.Get(d.Route("filemanager.items.zip") + "?folders[0]=" + id(contracts)).AssertOK().AssertDownload("Contracts.zip")
	d.GetJSON(d.Route("filemanager.items.zip") + "?folders[]=abc").AssertInvalid("folders")
	d.GetJSON(d.Route("filemanager.items.zip")).AssertNotFound()
}

func TestADroppedFolderKeepsItsStructure(t *testing.T) {
	d := newDesk(t).asMember()
	supplier := d.folder("Supplier XY", 0)

	d.upload(url.Values{"paths[]": {"Supplier XY", "../Supplier XY/Drawings", ""}},
		webtest.File{Name: "offer.pdf", Content: []byte("a")},
		webtest.File{Name: "drawing.pdf", Content: []byte("b")},
		webtest.File{Name: "loose.pdf", Content: []byte("c")},
	).AssertOK().AssertJSONPath("data.uploaded", 3)

	d.upload(url.Values{"paths[]": {strings.Repeat("a/", 501)}}, webtest.File{Name: "deep.txt", Content: []byte("x")}).AssertInvalid("paths.0")

	drawings := d.idOf("folders", "Drawings")
	equal(t, d.names("folders", "files"), []string{"Drawings", "Supplier XY"})
	d.AssertDatabaseHas("filemanager_folders", db.Values{"id": drawings, "parent_id": supplier})
	d.AssertDatabaseHas("filemanager_files", db.Values{"name": "offer.pdf", "folder_id": supplier})
	d.AssertDatabaseHas("filemanager_files", db.Values{"name": "drawing.pdf", "folder_id": drawings})
	d.AssertDatabaseHas("filemanager_files", db.Values{"name": "loose.pdf", "folder_id": nil})
}

func entriesOf(t *testing.T, res *webtest.Response) []string {
	t.Helper()
	packed, err := zip.NewReader(strings.NewReader(res.Body), int64(len(res.Body)))
	if err != nil {
		t.Fatal(err)
	}

	var entries []string
	for _, entry := range packed.File {
		described := entry.Name
		if !strings.HasSuffix(entry.Name, "/") {
			described += "=" + read(t, entry)
		}
		entries = append(entries, described)
	}
	slices.Sort(entries)

	return entries
}
