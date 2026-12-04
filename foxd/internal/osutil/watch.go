package osutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// WatchFile appelle changed à chaque écriture du fichier path (fermeture après écriture, ou remplacement
// atomique par renommage, comme WriteFile), sans scrutation (inotify). Son dossier peut ne pas exister
// encore : son parent est alors surveillé jusqu'à sa création. Rend la main à l'annulation de ctx.
func WatchFile(ctx context.Context, path string, changed func()) error {
	name := filepath.Base(path)
	return WatchDir(ctx, filepath.Dir(path), func(n string) bool { return n == name }, changed)
}

// WatchDir appelle changed quand un fichier du dossier dir dont le nom vérifie match est créé, écrit,
// renommé ou supprimé (inotify, sans scrutation). Le dossier peut ne pas exister encore (voir WatchFile) ;
// à sa création, changed est appelé s'il contient déjà un tel fichier.
func WatchDir(ctx context.Context, dir string, match func(name string) bool, changed func()) error {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "inotify") // non bloquant : Close interrompt la lecture
	defer f.Close()
	go func() { <-ctx.Done(); f.Close() }()

	parent, dirName := filepath.Dir(dir), filepath.Base(dir)
	const mask = syscall.IN_CLOSE_WRITE | syscall.IN_MOVED_TO | syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MOVED_FROM
	wdDir, errDir := syscall.InotifyAddWatch(fd, dir, mask)
	wdParent := -1
	if errDir != nil {
		if wdParent, err = syscall.InotifyAddWatch(fd, parent, syscall.IN_CREATE|syscall.IN_MOVED_TO); err != nil {
			return err
		}
	}
	buf := make([]byte, 16*(syscall.SizeofInotifyEvent+syscall.NAME_MAX+1))
	for {
		n, err := f.Read(buf)
		if err != nil {
			return nil // annulé
		}
		for off := 0; off+syscall.SizeofInotifyEvent <= n; {
			ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[off]))
			got := strings.TrimRight(string(buf[off+syscall.SizeofInotifyEvent:off+syscall.SizeofInotifyEvent+int(ev.Len)]), "\x00")
			off += syscall.SizeofInotifyEvent + int(ev.Len)
			switch {
			case int(ev.Wd) == wdParent && got == dirName:
				// Dossier créé : on le surveille lui (le parent n'intéresse plus).
				if wdDir, errDir = syscall.InotifyAddWatch(fd, dir, mask); errDir == nil {
					_, _ = syscall.InotifyRmWatch(fd, uint32(wdParent))
					wdParent = -1
					// Fichier déjà écrit entre la création du dossier et la surveillance : signalé.
					entries, _ := os.ReadDir(dir)
					for _, e := range entries {
						if match(e.Name()) {
							changed()
							break
						}
					}
				}
			case errDir == nil && int(ev.Wd) == wdDir && match(got):
				changed()
			}
		}
	}
}
