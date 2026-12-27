package filemanager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/storage"
)

const (
	// Keeps the name of the package that created it: disks in use already hold thumbnails and extracted text there.
	helperDirectory  = ".laravel-islands-filemanager"
	helperThumbnails = "thumbnails"
	helperText       = "text"

	maxVolumeKeyLength = 64
)

type Volume struct {
	Key      string
	Name     string
	Disk     string
	Direct   bool
	Root     string
	Visible  func(ctx context.Context) (bool, error)
	Writable func(ctx context.Context) (bool, error)
}

func checkVolumes(volumes []Volume, disks map[string]config.Disk) error {
	if len(volumes) == 0 {
		return errors.New("at least one volume is needed")
	}

	seen := map[string]bool{}
	for _, volume := range volumes {
		if volume.Key == "" || len(volume.Key) > maxVolumeKeyLength || seen[volume.Key] {
			return fmt.Errorf("the volume key %q is empty, too long or used twice", volume.Key)
		}
		seen[volume.Key] = true
		if _, ok := disks[volume.Disk]; !ok {
			return fmt.Errorf("the disk %q of the volume %q is not configured", volume.Disk, volume.Key)
		}
		if root := volume.root(); root != "" && !fs.ValidPath(root) {
			return fmt.Errorf("the root %q of the volume %q leaves its disk", volume.Root, volume.Key)
		}
	}

	return nil
}

func (v Volume) disk() *storage.Disk {
	return storage.Use(v.Disk)
}

func (v Volume) root() string {
	return strings.Trim(v.Root, "/")
}

func (v Volume) isLocal(ctx context.Context) bool {
	_, err := v.disk().Path(ctx, "")

	return err == nil
}

func (v Volume) helperPath(kind, hash, extension string) string {
	return path.Join(v.root(), helperDirectory, kind, hash[:2], hash[2:4], hash+"."+extension)
}

func (m *FileManager) volume(key string) (Volume, bool) {
	for _, volume := range m.cfg.Volumes {
		if volume.Key == key {
			return volume, true
		}
	}

	return Volume{}, false
}

func (m *FileManager) volumeOf(key string) (Volume, error) {
	volume, ok := m.volume(key)
	if !ok {
		return Volume{}, fmt.Errorf("filemanager: unknown volume %q", key)
	}

	return volume, nil
}

type location struct {
	volume Volume
	folder *folder
}

func (l location) folderID() *int64 {
	if l.folder == nil {
		return nil
	}

	return &l.folder.ID
}

func (l location) directory() string {
	if l.folder != nil && l.folder.DiskPath != nil {
		return *l.folder.DiskPath
	}

	return l.volume.root()
}

func (l location) inside(child *folder) location {
	return location{volume: l.volume, folder: child}
}
