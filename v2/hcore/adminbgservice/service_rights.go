package adminbgservice

import "strings"

// What Windows users may do in the service's directory, whose rights it takes from its DACL alone: the
// modes of os.MkdirAll mean nothing there.
const (
	// serviceDirectoryRights: SYSTEM and Administrators change it, every user reads it (the app reads
	// the build id there). The control secret has rights of its own (chownSecret).
	serviceDirectoryRights = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)"
	// privateDirectoryRights: SYSTEM and Administrators alone. The profile is in there, as it came and as
	// the engine runs it, and every user of the computer could read its servers and passwords.
	privateDirectoryRights = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	privateFileRights      = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"
)

// coreDirectoryName is the engine's folder in the service's directory (fullCoreDirectories).
const coreDirectoryName = "core"

// rightsBelow are the rights of the folder name in one with rights: the engine's, and all below it, is
// private.
func rightsBelow(rights, name string) string {
	if rights == privateDirectoryRights || strings.EqualFold(name, coreDirectoryName) {
		return privateDirectoryRights
	}
	return rights
}
