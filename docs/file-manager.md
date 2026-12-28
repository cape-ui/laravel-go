# File manager

Everything the `FileManager` component needs, in the shape the
[file manager contract](https://github.com/cape-ui/cape-ui/blob/main/docs/contracts/file-manager.md)
names: drives, folders, uploads, previews, comments, trash and search.

## Setup

The file manager brings a job and commands, so it is a package of the application:

```go
import "github.com/cape-ui/laravel-go/filemanager"

var Files = filemanager.New(func(cfg *filemanager.Config) {
	cfg.Access = policies.UseFiles().Allowed
	cfg.Volumes = []filemanager.Volume{
		{Key: "files", Name: "Files", Disk: "filemanager"},
		{Key: "projects", Name: "Projects", Disk: "server", Direct: true, Root: "Projects", Writable: policies.EditProjects().Allowed},
	}
})
```

```go
laravel.Options{
	Packages:   []laravel.Package{Files},
	Migrations: append(migrations.All, filemanager.Migrations(filemanager.Tables{})...),
	Configure: func(cfg *config.Config, _ *config.Env) {
		cfg.Filesystems.Disks["filemanager"] = config.LocalDisk{Root: "storage/app/filemanager"}
		cfg.Filesystems.Disks["server"] = config.LocalDisk{Root: "/srv/share"}
	},
}
```

Set `FILEMANAGER_HASH_SALT` in the environment and never change it afterwards: it decides where
files are stored. The application does not start without it, or with a drive whose disk is missing.

Keep the disks private. Files are only handed out through the file manager's own routes.

Tables made by `laravel-php` are kept as they are; the migration creates only what is missing. To
use other table names, give the same `filemanager.Tables{Prefix: "…", Users: "…"}` to `Migrations`
and to `cfg.Tables`.

## Routes

```go
signedIn := route.Middleware(auth.Authenticate{})
signedIn.Get("/files", handlers.Files).Name("files")
filemanager.Routes(signedIn.Prefix("/files/api"))
```

The prefix is free. The endpoints are named `filemanager.*`; when the router adds a name prefix of
its own, repeat it in `cfg.RouteNamePrefix`. `cfg.PageRoute` names the page (`files` by default):
search hits and the file manager's own links lead there.

## The page

`filemanager.Page` reads the opened drive, folder and file from the request and returns everything
the component takes as props:

```go
func Files(r *web.Request) *web.Response {
	props, err := filemanager.Page(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Files", inertia.Props{"fileManager": props})
}
```

```vue
<script setup>
import { FileManager } from '@cape-ui/cape-ui/vue';

defineProps({ fileManager: Object });
</script>

<template>
    <FileManager v-bind="fileManager" />
</template>
```

A separate frontend gets the same value with `web.JSON(props)`.

## Drives

| Field of `Volume` | Meaning |
| --- | --- |
| `Key` | stored with every file, never to be changed |
| `Name` | shown to people, translated with the application's language files |
| `Disk` | name of the disk |
| `Direct` | shows the real folders of the disk and changes them |
| `Root` | the folder of the disk the drive starts in |
| `Visible` | who sees the drive |
| `Writable` | who may change what is in it |

Without `Direct`, folders exist only in the database, and files lie on the disk under names nobody
can guess.

With `Direct`, changes made outside show up when a folder is opened. Names starting with a dot stay
hidden and cannot be given. The trash only marks such items; they are removed from the disk when
they are deleted for good.

## Access

Middleware on the routes is the first gate. On top of it, every endpoint asks four rules, each a
`func(ctx context.Context) (bool, error)` like the `Allowed` method of an ability:

| Rule | Decides |
| --- | --- |
| `cfg.Access` | who may use the file manager at all |
| `Volume.Visible` | who sees a drive |
| `Volume.Writable` | who may upload, change, delete, and open the trash |
| `cfg.Transfer` | who may copy and move between drives |

A rule left out allows everyone who is signed in.

## Uploads

| Setting | Meaning | Default |
| --- | --- | --- |
| `MaxUploadKilobytes` | one file | 512000 (500 MB) |
| `MaxRequestKilobytes` | all files sent together | 2048000 |

The component sends up to 20 files at a time, the package takes up to 50. A proxy in front of the
application needs the same limits.

The type of a file is read from its content, never from its name. Files open in a sandbox without
scripts; only PDFs are shown without it, as browsers refuse them there.

## Previews and text

JPEG, PNG, GIF, WebP, BMP and TIFF pictures get a thumbnail, their size, the date they were taken
and the camera.
These programs add more when they are installed:

| Program | Adds |
| --- | --- |
| `pdftoppm` (poppler) | thumbnails of PDFs |
| `pdftotext` (poppler) | search inside PDFs |
| `heif-convert` (libheif) | thumbnail, size, date and camera of HEIC pictures |
| `tesseract` | search inside scans and pictures |

On Debian and Ubuntu `heif-convert` comes with `libheif-examples` and needs `libheif-plugin-libde265`
to read the pictures of iPhones.

Text files and Office documents are searchable without them. `ExtractText: false` and `OCR: false`
switch the reading off, `OCRLanguages` names the languages (`eng`, or `deu+eng`). Text recognition
runs on the queue.

## People

Owners are looked up by `id` and `name` in the table `users`. For pictures or another source:

```go
cfg.People = func(ctx context.Context, ids []int64) (map[int64]filemanager.Person, error) {
	users, err := model.Query[models.User]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}

	people := map[int64]filemanager.Person{}
	for _, user := range users {
		people[user.ID] = filemanager.Person{Name: user.Name, Avatar: user.AvatarURL}
	}

	return people, nil
}
```

## Upkeep

Nothing is scheduled by the package. To empty the trash and to pick up changes on `Direct` drives
every night:

```go
func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("cape:files-purge-trash").DailyAt("03:15")
	s.Command("cape:files-scan").DailyAt("02:30")
}
```

The trash keeps items for 30 days. `TrashDays` changes that; `0` keeps them until someone empties it.

`cape:files-extract-text` and `cape:files-measure-images` fill in search text and picture details
of files stored before.

## In the global search

```go
var Search = search.Endpoint{
	Sources: []search.Source{filemanager.FileSource(), filemanager.FileContentSource()},
}
```

`FileSource` finds files and folders by name and notes, `FileContentSource` by the text inside.
Both show only what the person may see.
