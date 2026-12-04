// Package download : téléchargements volumineux avec reprise (Range) et vérification SHA-256.
package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	ErrNoSpace  = errors.New("no_space")
	ErrChecksum = errors.New("checksum")
)

// Progress : octets reçus, total, et vrai pendant la vérification finale.
type Progress func(got, total int64, verifying bool)

// Fetch télécharge vers part (repris s'il existe déjà), en essayant les adresses dans l'ordre,
// puis vérifie la somme SHA-256 (fichier supprimé si elle diffère). Le fichier vérifié reste à part.
func Fetch(ctx context.Context, client *http.Client, urls []string, part string, total int64, sha string, progress Progress) error {
	var err error
	for _, u := range urls {
		if err = fetchRange(ctx, client, u, part, total, progress); err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return err
	}
	progress(total, total, true)
	sum, err := SHA256File(ctx, part)
	if err != nil {
		return err
	}
	if sum != strings.ToLower(sha) {
		os.Remove(part)
		return ErrChecksum
	}
	return nil
}

// OpenPart ouvre un fichier partiel dans un dossier partagé entre les comptes (groupe users, sans bit
// sticky : les livres se suppriment d'un compte à l'autre). Ni le dossier ni le fichier ne peuvent être
// des liens symboliques : un autre compte pourrait sinon faire écrire foxd dans un fichier de la victime.
func OpenPart(path string, flag int) (*os.File, error) {
	name := filepath.Base(path)
	if name == "." || name == ".." || strings.ContainsRune(name, '/') {
		return nil, fmt.Errorf("nom de fichier invalide : %q", name)
	}
	dir, err := syscall.Open(filepath.Dir(path), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: filepath.Dir(path), Err: err}
	}
	defer syscall.Close(dir)
	fd, err := syscall.Openat(dir, name, flag|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o664)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s : pas un fichier ordinaire", path)
	}
	return f, nil
}

func fetchRange(ctx context.Context, client *http.Client, u, part string, total int64, progress Progress) error {
	f, err := OpenPart(part, os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	have, _ := f.Seek(0, io.SeekEnd)
	if total > 0 && have >= total {
		return nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
		// La suite doit commencer exactement là où le fichier s'arrête (sinon il serait corrompu).
		var start int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-", &start); err != nil || start != have {
			return fmt.Errorf("téléchargement : reprise refusée (%q)", resp.Header.Get("Content-Range"))
		}
	case http.StatusOK: // le serveur ignore la reprise : on repart de zéro
		if err := f.Truncate(0); err != nil {
			return err
		}
		have, _ = f.Seek(0, io.SeekStart)
	default:
		return fmt.Errorf("téléchargement : %s", resp.Status)
	}
	return Copy(ctx, f, resp.Body, have, total, progress)
}

var errTooBig = errors.New("téléchargement : le fichier dépasse la taille annoncée")

// Copy recopie r dans w en signalant la progression (au plus deux fois par seconde).
func Copy(ctx context.Context, w io.Writer, r io.Reader, got, total int64, progress Progress) error {
	buf := make([]byte, 256*1024)
	last := time.Time{}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			// Taille annoncée par le catalogue dépassée : serveur piégé ou erreur ; on s'arrête avant de remplir
			// le disque (le contrôle SHA-256 n'a lieu qu'à la fin).
			if total > 0 && got+int64(n) > total {
				return errTooBig
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			got += int64(n)
			if time.Since(last) > 500*time.Millisecond {
				progress(got, total, false)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			progress(got, total, false)
			if total > 0 && got < total {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func SHA256File(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Client : sans délai global (fichiers de plusieurs Go), seulement pour la connexion et les en-têtes.
func Client() *http.Client {
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 15 * time.Second}}
}
