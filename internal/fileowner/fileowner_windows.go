//go:build windows

package fileowner

import (
	"path/filepath"

	"github.com/spf13/afero"
	"golang.org/x/sys/windows"
)

// trustedInstaller owns Program Files and the system's own files.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

// Other names the account that owns path, or the link at path, when it is
// neither the running user nor one of the system's own. It is empty for a
// filesystem that keeps no owners.
func Other(afs afero.Fs, path string) (string, error) {
	if _, ok := afs.(*afero.OsFs); !ok {
		return "", nil
	}

	trusted, err := TrustedSIDs()
	if err != nil {
		return "", err
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}

	for _, p := range []string{path, resolved} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			return "", err
		}

		owner, _, err := sd.Owner()
		if err != nil {
			return "", err
		}

		if !IsTrusted(owner, trusted) {
			return owner.String(), nil
		}
	}

	return "", nil
}

// TrustedSIDs are the running user and the accounts that count as root:
// Administrators, SYSTEM and TrustedInstaller.
func TrustedSIDs() ([]*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}

	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return nil, err
	}

	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, err
	}

	installer, err := windows.StringToSid(trustedInstaller)
	if err != nil {
		return nil, err
	}

	return []*windows.SID{user.User.Sid, admins, system, installer}, nil
}

// IsTrusted reports whether sid is one of trusted.
func IsTrusted(sid *windows.SID, trusted []*windows.SID) bool {
	for _, t := range trusted {
		if sid != nil && sid.Equals(t) {
			return true
		}
	}

	return false
}
