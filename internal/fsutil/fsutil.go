// Package fsutil — общие помощники для работы с файлами.
package fsutil

import "os"

// WriteFileAtomic пишет файл через временный: сбой посреди записи не портит прежнее содержимое.
func WriteFileAtomic(path string, b []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, perm); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
