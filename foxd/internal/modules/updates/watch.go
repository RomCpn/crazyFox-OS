package updates

import (
	"context"
	"log"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Dossiers surveillés : la tâche quotidienne d'apt (apt-daily, hors de foxd) date update-stamp après avoir
// rafraîchi les listes, et dpkg remplace status à chaque paquet installé ou retiré (correctifs automatiques,
// terminal, logithèque).
var (
	periodicDir = "/var/lib/apt/periodic"
	dpkgDir     = "/var/lib/dpkg"
)

// aptSettle : apt et dpkg écrivent par rafales ; la liste est relue une fois le calme revenu.
var aptSettle = 5 * time.Second

// watchApt signale les changements faits hors de foxd (inotify, sans scrutation) : lists vaut vrai quand
// les listes ont été rafraîchies (nouvelles mises à jour possibles).
func watchApt(ctx context.Context, changed func(lists bool)) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		log.Printf("mises à jour : surveillance d'apt impossible : %v", err)
		return
	}
	f := os.NewFile(uintptr(fd), "inotify") // non bloquant : Close interrompt la lecture
	defer f.Close()
	go func() { <-ctx.Done(); f.Close() }()
	const mask = syscall.IN_CLOSE_WRITE | syscall.IN_ATTRIB | syscall.IN_MOVED_TO | syscall.IN_CREATE
	wdLists, err1 := syscall.InotifyAddWatch(fd, periodicDir, mask)
	wdDpkg, err2 := syscall.InotifyAddWatch(fd, dpkgDir, mask)
	if err1 != nil && err2 != nil {
		log.Printf("mises à jour : surveillance d'apt impossible : %v", err1)
		return
	}

	events := make(chan bool, 16)
	go func() {
		defer close(events)
		buf := make([]byte, 16*(syscall.SizeofInotifyEvent+syscall.NAME_MAX+1))
		for {
			n, err := f.Read(buf)
			if err != nil {
				return
			}
			for off := 0; off+syscall.SizeofInotifyEvent <= n; {
				ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[off]))
				name := strings.TrimRight(string(buf[off+syscall.SizeofInotifyEvent:off+syscall.SizeofInotifyEvent+int(ev.Len)]), "\x00")
				off += syscall.SizeofInotifyEvent + int(ev.Len)
				switch {
				case int(ev.Wd) == wdLists && err1 == nil && name == "update-stamp":
					events <- true
				case int(ev.Wd) == wdDpkg && err2 == nil && name == "status":
					events <- false
				}
			}
		}
	}()

	var settle <-chan time.Time
	lists := false
	for {
		select {
		case l, ok := <-events:
			if !ok {
				return
			}
			lists = lists || l
			settle = time.After(aptSettle)
		case <-settle:
			changed(lists)
			lists, settle = false, nil
		}
	}
}

// aptChanged : liste relue et publiée ; une notification si les listes ont été rafraîchies. Pendant une
// opération de foxd, sa fin s'en charge déjà.
func (m *Module) aptChanged(lists bool) {
	st := m.state()
	if st.Running != "" || m.bus == nil {
		return
	}
	m.bus.Publish("updates.changed", st)
	if lists {
		m.announce(st)
	}
}
