package events

import (
	"bytes"
	"context"
	"sync"
	"syscall"
)

// Une seule socket netlink pour tout foxd : chaque événement du noyau (tous sous-systèmes confondus) ne
// réveille qu'un lecteur, qui le distribue aux abonnés de son sous-système.
var uevents struct {
	sync.Mutex
	started, failed bool
	subs            map[*ueventSub]struct{}
}

type ueventSub struct {
	want []byte
	ch   chan struct{}
}

// Uevents signale (canal coalescent, comme Follow) les événements du noyau (branchement, retrait d'un
// périphérique, luminosité changée…) dont le sous-système est subsystem : socket netlink, sans processus ni
// scrutation. Nil si la socket ne peut pas être ouverte.
func Uevents(ctx context.Context, subsystem string) <-chan struct{} {
	uevents.Lock()
	defer uevents.Unlock()
	if !uevents.started {
		uevents.started = true
		uevents.failed = !startUevents()
	}
	if uevents.failed {
		return nil
	}
	s := &ueventSub{want: []byte("SUBSYSTEM=" + subsystem + "\x00"), ch: make(chan struct{}, 1)}
	uevents.subs[s] = struct{}{}
	go func() {
		<-ctx.Done()
		uevents.Lock()
		delete(uevents.subs, s)
		uevents.Unlock()
	}()
	return s.ch
}

// startUevents ouvre la socket et lance son lecteur (pour toute la vie de foxd).
func startUevents() bool {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.NETLINK_KOBJECT_UEVENT)
	if err != nil {
		return false
	}
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: 1}); err != nil {
		syscall.Close(fd)
		return false
	}
	uevents.subs = map[*ueventSub]struct{}{}
	go func() {
		buf := make([]byte, 16<<10)
		for {
			n, _, err := syscall.Recvfrom(fd, buf, 0)
			if err == syscall.ENOBUFS || err == syscall.EINTR {
				continue // rafale perdue ou signal : on continue
			}
			if err != nil {
				return
			}
			dispatchUevent(append(buf[:n:n], 0))
		}
	}()
	return true
}

func dispatchUevent(msg []byte) {
	uevents.Lock()
	defer uevents.Unlock()
	for s := range uevents.subs {
		if bytes.Contains(msg, s.want) {
			select {
			case s.ch <- struct{}{}:
			default:
			}
		}
	}
}
