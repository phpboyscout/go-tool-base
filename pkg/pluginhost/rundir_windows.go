//go:build windows

package pluginhost

import (
	"golang.org/x/sys/windows"

	"gitlab.com/phpboyscout/go/errors"
)

// removalRefusedForNow is a refusal Windows lifts on its own: for a moment
// after a process ends, its executable cannot be deleted, as Go's own
// toolchain also finds.
func removalRefusedForNow(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// stillActive is the exit code Windows reports for a process still running.
const stillActive = 259

// restrictRunDir gives the directory the host's user as owner and an access
// list granting that user alone, inherited by all it holds. Go's chmod does
// nothing here, and the directory would otherwise inherit TEMP's list, which
// also grants Administrators and SYSTEM (spec 0223 D24).
func restrictRunDir(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return errors.Wrap(err, "reading the host's user")
	}

	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return errors.Wrap(err, "building the run directory's access list")
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return errors.Wrap(err, "building the run directory's access list")
	}

	return errors.Wrap(windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		user.User.Sid, nil, dacl, nil), "restricting the run directory")
}

// processAlive treats a process it may not open as alive, so its directory is
// left alone.
func processAlive(pid int) bool {
	id, ok := windowsPID(pid)
	if !ok {
		return false
	}

	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, id)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var code uint32

	return windows.GetExitCodeProcess(h, &code) != nil || code == stillActive
}

// ownedDir reports whether path is a directory the host's user owns. Windows
// has no uid, so the argument is unused.
func ownedDir(path string, _ int) bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}

	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}

	owner, _, err := sd.Owner()

	return err == nil && owner.Equals(user.User.Sid)
}

// giveToOwner refuses a named user: Windows keeps no system trust file (spec
// 0223 D54), so nothing runs a plugin as anyone else.
func (d runDir) giveToOwner(string) error {
	if d.owner != nil {
		return ErrSystemTrustUnsupported
	}

	return nil
}
