package helper

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Comptes et groupes lus directement dans /etc/passwd et /etc/group (foxd et foxd-helper), sans lancer
// getent : les comptes de CrazyFox sont locaux.

// Account : compte humain de /etc/passwd.
type Account struct {
	Name, FullName, Home string
	UID                  int
}

// Passwd, Group : fichiers lus (remplacés dans les tests).
var Passwd, Group = "/etc/passwd", "/etc/group"

func fields(path string, n int, each func(p []string)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if p := strings.Split(sc.Text(), ":"); len(p) >= n {
			each(p)
		}
	}
}

// Accounts : comptes humains (HumanUID), dans l'ordre de /etc/passwd.
func Accounts() []Account {
	var out []Account
	fields(Passwd, 7, func(p []string) {
		if uid, err := strconv.Atoi(p[2]); err == nil && HumanUID(uid) {
			full, _, _ := strings.Cut(p[4], ",")
			out = append(out, Account{Name: p[0], FullName: full, Home: p[5], UID: uid})
		}
	})
	return out
}

// GroupMembers : membres déclarés du groupe (liste de /etc/group, sans le groupe principal des comptes).
func GroupMembers(group string) []string {
	var out []string
	fields(Group, 4, func(p []string) {
		if p[0] == group && p[3] != "" && out == nil {
			out = strings.Split(p[3], ",")
		}
	})
	return out
}

// Admins : comptes administrateurs (membres du groupe AdminGroup).
func Admins() []string { return GroupMembers(AdminGroup) }
