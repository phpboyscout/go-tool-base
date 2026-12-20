package pluginhost

import (
	"os/user"
	"strconv"

	"gitlab.com/phpboyscout/go/errors"
)

// RunAs is the user a system trust describes a plugin as, so root never runs
// it (spec 0223 D55).
type RunAs struct {
	Name   string
	UID    uint32
	GID    uint32
	Groups []uint32
}

// LookupRunAs is the account called name, with its primary and
// supplementary groups.
func LookupRunAs(name string) (RunAs, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return RunAs{}, errors.Wrapf(err, "looking up the user %s", name)
	}

	uid, err := parseID(name, "uid", u.Uid)
	if err != nil {
		return RunAs{}, err
	}

	gid, err := parseID(name, "gid", u.Gid)
	if err != nil {
		return RunAs{}, err
	}

	ids, err := u.GroupIds()
	if err != nil {
		return RunAs{}, errors.Wrapf(err, "reading the groups of %s", name)
	}

	as := RunAs{Name: u.Username, UID: uid, GID: gid}

	for _, id := range ids {
		g, err := parseID(name, "group id", id)
		if err != nil {
			return RunAs{}, err
		}

		as.Groups = append(as.Groups, g)
	}

	return as, nil
}

func parseID(user, kind, id string) (uint32, error) {
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		return 0, errors.Newf("the user %s has a %s that is not numeric (%s)", user, kind, id)
	}

	return uint32(n), nil
}
