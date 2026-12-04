package helper

import (
	"os/user"
	"slices"
)

// AdminGroup : groupe des administrateurs (polkit, sudo, gestion des imprimantes).
const AdminGroup = "sudo"

// IsAdmin : le compte en cours est administrateur (membre du groupe sudo, lu dans /etc/group).
func IsAdmin() bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	g, err := user.LookupGroup(AdminGroup)
	if err != nil {
		return false
	}
	ids, err := u.GroupIds()
	return err == nil && slices.Contains(ids, g.Gid)
}
