package install

import (
	"fmt"
	"os"
	"path/filepath"
)

func ensureNoSymlink(path string) error {
	for cur := filepath.Clean(path); ; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		switch {
		case err == nil:
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing symlink path component: %s", cur)
			}
		case !os.IsNotExist(err):
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
	}
}

func mkdirAllNoSymlink(path string) error {
	if err := ensureNoSymlink(path); err != nil {
		return err
	}
	return os.MkdirAll(path, 0o755)
}

func readFileNoSymlink(path string) ([]byte, error) {
	if err := ensureNoSymlink(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func writeFileNoSymlink(path string, raw []byte, perm os.FileMode) error {
	if err := ensureNoSymlink(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, raw, perm)
}
