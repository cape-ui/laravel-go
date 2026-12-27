//go:build !unix

package filemanager

func inode(string) (uint64, bool) {
	return 0, false
}
