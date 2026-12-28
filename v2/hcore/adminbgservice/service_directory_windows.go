//go:build windows

package adminbgservice

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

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
	// the parent first: who can write it can replace the directory in it
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := secureDirectory(path, serviceDirectoryRights); err != nil {
			return fmt.Errorf("prepare the service directory %s: %w", path, err)
		}
	}
	if err := removeUntrusted(dir, serviceDirectoryRights); err != nil {
		return err
	}
	// made here, or the service would make it with the rights of dir
	return secureDirectory(filepath.Join(dir, coreDirectoryName), privateDirectoryRights)
}

// prepareCoreDirectory makes the engine's folder, for a service whose folder was removed since the
// install. The engine runs also where its rights can not be set.
func prepareCoreDirectory(path string) error {
	if filepath.Dir(path) == defaultControlDataDir() {
		err := secureDirectory(path, privateDirectoryRights)
		if err == nil {
			return nil
		}
		log.Printf("admin_bgservice: other users of this computer may read the engine's folder: %v", err)
	}
	return os.MkdirAll(path, 0o700)
}

// secureDirectory creates path, or takes it over, with the rights given and Administrators as its
// owner: an owner can always change the rights.
func secureDirectory(path string, rights string) error {
	descriptor, err := windows.SecurityDescriptorFromString(rights)
	if err != nil {
		return err
	}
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
	return setRights(path, descriptor)
}

// setRights gives path descriptor's rights and Administrators as its owner. What is in a directory and
// inherits its rights gets them too.
func setRights(path string, descriptor *windows.SECURITY_DESCRIPTOR) error {
	handle, err := openForSecurity(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		administrators, nil, dacl, nil)
}

// removeUntrusted removes what neither SYSTEM nor an administrator made in dir, and gives the
// directories that stay their rights (rightsBelow). dir is secured before, so nothing is added meanwhile.
func removeUntrusted(dir string, rights string) error {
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
			below := rightsBelow(rights, entry.Name())
			if err := secureDirectory(path, below); err != nil {
				return fmt.Errorf("secure %s: %w", path, err)
			}
			if err := removeUntrusted(path, below); err != nil {
				return err
			}
		} else if rights == privateDirectoryRights {
			// one of an older version, that every user could read
			descriptor, err := windows.SecurityDescriptorFromString(privateFileRights)
			if err != nil {
				return err
			}
			if err := setRights(path, descriptor); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("secure %s: %w", path, err)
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
