//go:build windows

package adminbgservice

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// serviceDirectoryRights: SYSTEM and Administrators change it, every user reads it (the app reads
// the build id there). The control secret has rights of its own (chownSecret).
const serviceDirectoryRights = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"

// prepareServiceDirectory makes the service's directory one that only administrators can write.
// ProgramData lets every user create folders and files: another user of the computer could make
// this one before Hiddify is installed, with a control secret of their choice in it, and the
// install kept that secret. What such a user put there goes; what an administrator or the service
// wrote stays, so an update keeps the secret.
func prepareServiceDirectory(dir, action string) error {
	// a directory set by the environment is its owner's; the other commands run without rights
	if action != "install" || dir != defaultControlDataDir() {
		return os.MkdirAll(dir, 0o755)
	}
	if err := enableFilePrivileges(); err != nil {
		return fmt.Errorf("prepare the service directory: %w", err)
	}
	descriptor, err := windows.SecurityDescriptorFromString(serviceDirectoryRights)
	if err != nil {
		return err
	}
	// the parent first: who can write it can replace the directory in it
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := secureDirectory(path, descriptor); err != nil {
			return fmt.Errorf("prepare the service directory %s: %w", path, err)
		}
	}
	return removeUntrusted(dir, descriptor)
}

// secureDirectory creates path, or takes it over, with descriptor's rights and Administrators as its
// owner: an owner can always change the rights.
func secureDirectory(path string, descriptor *windows.SECURITY_DESCRIPTOR) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes := &windows.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(*attributes))
	err = windows.CreateDirectory(name, attributes)
	if err == windows.ERROR_ALREADY_EXISTS {
		var plain bool
		if plain, _, err = inspect(path); err == nil && !plain {
			// a link to another place, or a file
			if err = os.Remove(path); err == nil {
				err = windows.CreateDirectory(name, attributes)
			}
		}
	}
	if err != nil {
		return err
	}
	handle, err := openForSecurity(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	rights, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		administrators, nil, rights, nil)
}

// removeUntrusted removes what neither SYSTEM nor an administrator made in dir, and gives the
// directories that stay the same rights. dir is secured before, so nothing is added meanwhile.
func removeUntrusted(dir string, descriptor *windows.SECURITY_DESCRIPTOR) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		directory, trusted, err := inspect(path)
		if os.IsNotExist(err) {
			continue // a file of the running service, replaced or removed meanwhile
		}
		if err != nil {
			return fmt.Errorf("check %s: %w", path, err)
		}
		if !trusted {
			if err := os.RemoveAll(path); err != nil {
				return fmt.Errorf("remove a file another user put in the service directory: %w", err)
			}
			continue
		}
		if directory {
			if err := secureDirectory(path, descriptor); err != nil {
				return fmt.Errorf("secure %s: %w", path, err)
			}
			if err := removeUntrusted(path, descriptor); err != nil {
				return err
			}
		}
	}
	return nil
}

// inspect looks at path itself, not at what a link there points to: whether it is a real directory,
// and whether SYSTEM or Administrators own it. A link is never trusted: the service makes none.
func inspect(path string) (directory bool, trusted bool, err error) {
	handle, err := openForSecurity(path, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return false, false, err
	}
	defer windows.CloseHandle(handle)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return false, false, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false, false, nil
	}
	descriptor, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false, false, err
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return false, false, err
	}
	trusted = owner != nil && (owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid))
	return info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0, trusted, nil
}

// openForSecurity opens a file or a directory itself, whatever its rights say (see
// enableFilePrivileges).
func openForSecurity(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// enableFilePrivileges turns on the rights an administrator has but does not use by default: to
// take over files whose own rights shut administrators out.
func enableFilePrivileges() error {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	for _, privilege := range []string{"SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege"} {
		name, err := windows.UTF16PtrFromString(privilege)
		if err != nil {
			return err
		}
		state := windows.Tokenprivileges{PrivilegeCount: 1}
		if err := windows.LookupPrivilegeValue(nil, name, &state.Privileges[0].Luid); err != nil {
			return err
		}
		state.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
		// a right this administrator does not have is no error here; the open that needs it fails
		if err := windows.AdjustTokenPrivileges(token, false, &state, 0, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func writeBuildStamp(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}
