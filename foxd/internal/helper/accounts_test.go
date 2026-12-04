package helper

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAccounts(t *testing.T) {
	d := t.TempDir()
	Passwd, Group = filepath.Join(d, "passwd"), filepath.Join(d, "group")
	defer func() { Passwd, Group = "/etc/passwd", "/etc/group" }()
	_ = os.WriteFile(Passwd, []byte("root:x:0:0:root:/root:/bin/bash\nanne:x:1000:1000:Anne Martin,,,:/home/anne:/bin/bash\n"+
		"nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\nbref:x:1001\n"), 0o644)
	_ = os.WriteFile(Group, []byte("cdrom:x:24:anne\nsudo:x:27:anne,paul\nvide:x:30:\n"), 0o644)
	if a := Accounts(); len(a) != 1 || a[0] != (Account{Name: "anne", FullName: "Anne Martin", Home: "/home/anne", UID: 1000}) {
		t.Fatal(a)
	}
	if !slices.Equal(Admins(), []string{"anne", "paul"}) || GroupMembers("vide") != nil || GroupMembers("absent") != nil {
		t.Fatal(Admins())
	}
}
