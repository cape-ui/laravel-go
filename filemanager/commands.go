package filemanager

import (
	"context"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

const filesPerStep = 200

type purgeTrash struct{}

func (*purgeTrash) Name() string { return "cape:files-purge-trash" }
func (*purgeTrash) Description() string {
	return "Delete files that have been in the trash longer than TrashDays"
}

func (*purgeTrash) Run(ctx context.Context, c *console.Console) error {
	m := From(ctx)
	if m.cfg.TrashDays <= 0 {
		c.Info("The trash is kept until it is emptied by hand.")

		return nil
	}

	count, err := m.purgeOlderThan(ctx, m.cfg.TrashDays)
	if err != nil {
		return err
	}
	c.Successf("%d items deleted.", count)

	return nil
}

type scanVolumes struct{}

func (*scanVolumes) Name() string { return "cape:files-scan" }
func (*scanVolumes) Description() string {
	return "Pick up changes made outside the file manager on volumes that show a real folder structure"
}

func (*scanVolumes) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "VOLUME", Description: "Only this volume"}}
}

func (*scanVolumes) Run(ctx context.Context, c *console.Console) error {
	m := From(ctx)
	if len(c.Args) > 0 {
		if volume, ok := m.volume(c.Args[0]); !ok || !volume.Direct {
			return fmt.Errorf("there is no volume %q that shows a real folder structure", c.Args[0])
		}
	}

	for _, volume := range m.cfg.Volumes {
		if !volume.Direct || (len(c.Args) > 0 && volume.Key != c.Args[0]) {
			continue
		}
		levels, err := m.scanTree(ctx, location{volume: volume})
		if err != nil {
			return err
		}
		c.Successf("%s: %d folders checked.", volume.Name, levels)
	}

	return nil
}

type extractTexts struct {
	all bool
}

func (*extractTexts) Name() string { return "cape:files-extract-text" }
func (*extractTexts) Description() string {
	return "Make the text inside stored files searchable"
}

func (e *extractTexts) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&e.all, "all", false, "Extract again for files that already have searchable text")
}

func (e *extractTexts) Run(ctx context.Context, c *console.Console) error {
	m := From(ctx)
	count := 0
	err := m.eachFile(ctx, func(query *db.Query) *db.Query {
		if e.all {
			return query
		}

		return query.WhereNotIn("id", m.table(contentsTable).Select("file_id"))
	}, func(source file) error {
		if !m.hasText(ctx, source) {
			return nil
		}
		count++
		if err := queue.DispatchSync(ctx, ExtractFileText{FileID: source.ID}); err != nil {
			c.Warnf("File %d: %v", source.ID, err)
		}

		return nil
	})
	if err != nil {
		return err
	}
	c.Successf("Extracted text from %d files.", count)

	return nil
}

type measureImages struct{}

func (*measureImages) Name() string { return "cape:files-measure-images" }
func (*measureImages) Description() string {
	return "Record size, capture date and camera of stored images that have none yet"
}

func (*measureImages) Run(ctx context.Context, c *console.Console) error {
	m := From(ctx)
	count := 0
	err := m.eachFile(ctx, func(query *db.Query) *db.Query {
		return query.WhereLike("mime_type", "image/%", false).WhereNull("width")
	}, func(source file) error {
		volume, ok := m.volume(source.Volume)
		if !ok {
			return nil
		}

		return withLocalCopy(ctx, volume, valueOr(source.Path, ""), func(path string) error {
			return withReadablePicture(ctx, source, path, func(path string) error {
				details := inspect(source, path)
				if details == nil {
					return nil
				}
				count++

				return m.update(ctx, filesTable, source.ID, details)
			})
		})
	})
	if err != nil {
		return err
	}
	c.Successf("Measured %d images.", count)

	return nil
}

func (m *FileManager) eachFile(ctx context.Context, narrow func(query *db.Query) *db.Query, use func(source file) error) error {
	for last := int64(0); ; {
		batch, err := narrow(m.files()).WhereGt("id", last).OrderBy("id").Limit(filesPerStep).Get[file](ctx)
		if err != nil || len(batch) == 0 {
			return err
		}
		for _, source := range batch {
			if err := use(source); err != nil {
				return err
			}
		}
		last = batch[len(batch)-1].ID
	}
}
