//go:build !windows

package core

import (
	"fmt"
	"os"
)

// enforcePrivateDir keeps the historical POSIX permission check.
func enforcePrivateDir(path string, info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private directory %q has unsafe permissions %o", path, info.Mode().Perm())
	}
	return nil
}
