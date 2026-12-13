//go:build windows

package pluginhost

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"gitlab.com/phpboyscout/go/errors"
)

// fileDeleteChild is FILE_DELETE_CHILD, which x/sys/windows does not name.
const fileDeleteChild = 0x40

// replaceRights let a holder replace or remove what is already there, or
// take control of it.
const replaceRights = windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER |
	windows.GENERIC_WRITE | windows.GENERIC_ALL | fileDeleteChild

// addRights let a holder change a file, or add an entry to a directory.
const addRights = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | windows.FILE_WRITE_EA |
	windows.FILE_WRITE_ATTRIBUTES

// trustedInstaller owns Program Files and the system's own files.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

// checkOneOwner applies D27 on Windows, where Administrators, SYSTEM and
// TrustedInstaller count as root: path must be owned by one of them or the
// running user, and grant write to nobody else.
func checkOneOwner(path string, _ int, strict bool) error {
	trusted, err := trustedSIDs()
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "%s: %v", path, err)
	}

	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "%s: reading its security: %v", path, err)
	}

	owner, _, err := sd.Owner()
	if err != nil || !isTrusted(owner, trusted) {
		return errors.WithHint(errors.Wrapf(ErrPluginRefused, "%s is owned by %s", path, owner),
			"A plugin, and every folder above it, must be owned by you, Administrators or SYSTEM.")
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "%s: reading its access list: %v", path, err)
	}

	if dacl == nil {
		return errors.Wrapf(ErrPluginRefused, "%s has no access list, so anyone can write it", path)
	}

	refused := uint32(replaceRights)
	if strict {
		refused |= addRights
	}

	return checkACL(path, dacl, trusted, windows.ACCESS_MASK(refused))
}

func checkACL(path string, dacl *windows.ACL, trusted []*windows.SID, refused windows.ACCESS_MASK) error {
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return errors.Wrapf(ErrPluginRefused, "%s: reading its access list: %v", path, err)
		}

		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}

		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Mask&refused != 0 && !isTrusted(sid, trusted) {
			return errors.WithHint(errors.Wrapf(ErrPluginRefused, "%s can be written by %s", path, sid),
				"Remove write access for everyone but you, Administrators and SYSTEM.")
		}
	}

	return nil
}

func trustedSIDs() ([]*windows.SID, error) {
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

func isTrusted(sid *windows.SID, trusted []*windows.SID) bool {
	for _, t := range trusted {
		if sid != nil && sid.Equals(t) {
			return true
		}
	}

	return false
}
