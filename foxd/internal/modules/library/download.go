package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"crazyfox/foxd/internal/download"
	"crazyfox/foxd/internal/sysinfo"
)

// Download : un téléchargement (ou un import depuis une clé USB) de la file d'attente.
type Download struct {
	ID       string `json:"id"` // uuid OPDS, ou « usb:<fichier> »
	Title    string `json:"title"`
	Name     string `json:"name"`
	Flavour  string `json:"flavour"`
	Size     int64  `json:"size"`
	Got      int64  `json:"got"`
	State    string `json:"state"` // queued, downloading, verifying, paused, error
	Error    string `json:"error,omitempty"`
	Speed    int64  `json:"speed"`              // octets/s
	Source   string `json:"source"`             // opds, usb
	URL      string `json:"url"`                // .meta4, ou chemin du fichier à importer
	Replaces string `json:"replaces,omitempty"` // fichier remplacé (mise à jour d'un contenu)
}

// Fetcher récupère le fichier d'un téléchargement dans dir ; progress(got, total) au fil de l'eau.
// Renvoie le nom du fichier installé.
type Fetcher func(ctx context.Context, d *Download, dir string, progress func(got, total int64, verifying bool)) (string, error)

var (
	ErrNoSpace  = download.ErrNoSpace
	ErrChecksum = download.ErrChecksum
	ErrNotZIM   = errors.New("not_zim")
)

// HTTPFetcher : metalink → téléchargement avec reprise (Range) → vérification SHA-256.
func HTTPFetcher(client *http.Client) Fetcher {
	return func(ctx context.Context, d *Download, dir string, progress func(got, total int64, verifying bool)) (string, error) {
		if d.Source == "usb" {
			return importFile(ctx, d.URL, dir, progress)
		}
		meta, err := getMeta4(ctx, client, d.URL)
		if err != nil {
			return "", err
		}
		partDir := filepath.Join(dir, ".partial")
		if err := os.MkdirAll(partDir, 0o2775); err != nil {
			return "", err
		}
		part := filepath.Join(partDir, meta.Name+".part")
		have := int64(0)
		if st, err := os.Stat(part); err == nil {
			have = st.Size()
		}
		if free := sysinfo.FreeBytes(dir); free > 0 && free < meta.Size-have+(1<<30) {
			return "", ErrNoSpace
		}
		// Adresse directe (redirigée vers un miroir proche), puis les miroirs du metalink.
		urls := append([]string{strings.TrimSuffix(d.URL, ".meta4")}, meta.URLs...)
		if err := download.Fetch(ctx, client, urls, part, meta.Size, meta.SHA256, download.Progress(progress)); err != nil {
			return "", err
		}
		final := filepath.Join(dir, meta.Name)
		if err := os.Rename(part, final); err != nil {
			return "", err
		}
		_ = os.Chmod(final, 0o644) // lisible par tous les comptes ; seul celui qui l'a téléchargé le modifie ou le supprime (bit sticky)
		return meta.Name, nil
	}
}

func getMeta4(ctx context.Context, client *http.Client, u string) (Meta4, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	resp, err := client.Do(req)
	if err != nil {
		return Meta4{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Meta4{}, fmt.Errorf("metalink : %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Meta4{}, err
	}
	return ParseMeta4(data)
}

// importFile copie un .zim (clé USB…) dans la bibliothèque.
func importFile(ctx context.Context, src, dir string, progress func(got, total int64, verifying bool)) (string, error) {
	name := filepath.Base(src)
	if !validFile(name) || !IsZIM(src) {
		return "", ErrNotZIM
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return "", err
	}
	if free := sysinfo.FreeBytes(dir); free > 0 && free < st.Size()+(1<<30) {
		return "", ErrNoSpace
	}
	partDir := filepath.Join(dir, ".partial")
	if err := os.MkdirAll(partDir, 0o2775); err != nil {
		return "", err
	}
	part := filepath.Join(partDir, name+".part")
	out, err := download.OpenPart(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return "", err
	}
	if err := download.Copy(ctx, out, in, 0, st.Size(), download.Progress(progress)); err != nil {
		out.Close()
		os.Remove(part)
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(part, filepath.Join(dir, name)); err != nil {
		return "", err
	}
	_ = os.Chmod(filepath.Join(dir, name), 0o644)
	return name, nil
}

// IsZIM vérifie le nombre magique d'un fichier ZIM (5A 49 4D 04).
func IsZIM(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 4)
	if _, err := io.ReadFull(f, b); err != nil {
		return false
	}
	return b[0] == 0x5A && b[1] == 0x49 && b[2] == 0x4D && b[3] == 0x04
}
