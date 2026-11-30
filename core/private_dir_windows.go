//go:build windows

package core

import (
	"os"
	"os/user"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// enforcePrivateDir replaces the directory DACL with an owner-only one, since
// POSIX mode bits carry no ACL information on Windows.
func enforcePrivateDir(path string, _ os.FileInfo) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(privateDirSDDL(u.Uid))
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		abs,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil,
	)
}
