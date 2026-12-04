package copytorrents

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Simulation (make dev) : quatre fichiers à envoyer, dont deux avec une étiquette de site, copie de
// 6 secondes avec progression. Le premier est déjà dans le dossier simulé du PC de destination, rangé
// dans un dossier (même taille : « déjà là-bas ? »). Le registre des envois s'applique.
func (m *Module) mockPlan(ctx context.Context, c Config, match bool) *Plan {
	files := withClean(mockFiles(), c)
	reg := m.sentFor(c)
	files = slices.DeleteFunc(files, func(f File) bool {
		size, ok := reg[f.Path]
		return ok && size == f.Size
	})
	if match {
		files = m.withMatches(ctx, c, files)
	}
	return newPlan(files)
}

// mockFiles : dossier simulé des torrents.
func mockFiles() []File {
	return []File{
		{Path: "FILMS/Le Grand Voyage (2024).mkv", Size: 2_147_483_648},
		{Path: "FILMS/[ www.Torrent911.io ] Les.Renards.du.Nord.2023.FRENCH.1080p.mkv", Size: 1_610_612_736},
		{Path: "SERIES/[ OxTorrent.com ] Renards S01/Renards.S01E01.mkv", Size: 734_003_200},
		{Path: "SERIES/[ OxTorrent.com ] Renards S01/Renards.S01E02 [FRENCH].mkv", Size: 698_351_616},
	}
}

func (m *Module) mockCopy(ctx context.Context, plan *Plan) Result {
	const steps = 24
	var sent int64
	done := 0
	for i := 1; i <= steps; i++ {
		select {
		case <-ctx.Done():
			return Result{Error: "ct_cancelled", Copied: done}
		case <-time.After(250 * time.Millisecond):
		}
		sent = plan.Bytes * int64(i) / steps
		var acc int64
		file := ""
		done = 0
		for _, f := range plan.Files {
			acc += f.Size
			if acc <= sent {
				done++
			} else if file == "" {
				file = f.Path
			}
		}
		left := time.Duration(steps-i) * 250 * time.Millisecond
		m.setProgress(func(p *Progress) {
			p.Bytes, p.Percent, p.Done, p.File = sent, float64(sent)*100/float64(plan.Bytes), done, file
			p.Speed, p.ETA = "14.20MB/s", fmt.Sprintf("0:00:%02d", int(left.Seconds()))
		})
		m.publish()
	}
	m.mu.Lock()
	c := m.cfg
	m.mu.Unlock()
	r := Result{OK: true, Copied: len(plan.Files), Bytes: plan.Bytes}
	add := map[string]int64{}
	for _, f := range plan.Files {
		add[f.Path] = f.Size
	}
	m.updateSent(c, add, nil)
	if c.DeleteAfter {
		r.Deleted = len(plan.Files)
	}
	return r
}

// mockLibrary : dossier simulé du PC de destination, avec un exemple de chaque problème.
func mockLibrary() []Entry {
	files := []string{
		"FILMS/Le Grand Voyage (2024)/Le Grand Voyage (2024).mkv",
		"FILMS/Le Grand Voyage (2024)/sous-titres.fr.srt",
		"FILMS/[ www.Torrent911.io ] Les.Renards.du.Nord.2023.FRENCH.1080p.mkv",
		"FILMS/Mission: Lune.mkv",
		"FILMS/La Forêt.mkv",
		"FILMS/Renards.S01E03.mkv",
		"FILMS/Gros Fichier.mkv.!qB",
		"FILMS ANIMATION/Le Petit Renard (2019).mkv",
		"SERIES/[ OxTorrent.com ] Renards S01/Renards.S01E01.mkv",
		"SERIES/[ OxTorrent.com ] Renards S01/Renards.S01E02 [FRENCH].mkv",
		"SERIES/Les Terriers/Saison 1/Les Terriers S01E01.mkv",
		"SERIES/Les Terriers/Saison 1/Bonus making of.mkv",
		"SERIES/Les Terriers.S02E01.mkv",
		"DOCUMENTAIRES/La vie des renards ?.mp4",
	}
	seen := map[string]bool{}
	var out []Entry
	for _, f := range files {
		parts := strings.Split(f, "/")
		for i := 1; i < len(parts); i++ {
			d := strings.Join(parts[:i], "/")
			if !seen[d] {
				seen[d] = true
				out = append(out, Entry{Path: d, Dir: true})
			}
		}
		out = append(out, Entry{Path: f, Size: 700_000_000})
	}
	out[2].Size = 2_147_483_648 // FILMS/Le Grand Voyage (2024)/Le Grand Voyage (2024).mkv
	return out
}

// mockRename renomme dans le dossier simulé (avec les mêmes refus que crazyfox-to-pc).
func (m *Module) mockRename(list []Rename) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(list))
	for i, r := range list {
		to := path.Join(path.Dir(r.Path), r.Name)
		out[i] = "missing"
		if slices.ContainsFunc(m.mockLib, func(e Entry) bool { return e.Path == to }) {
			out[i] = "exists"
			continue
		}
		for j, e := range m.mockLib {
			if e.Path == r.Path {
				m.mockLib[j].Path, out[i] = to, "ok"
			} else if strings.HasPrefix(e.Path, r.Path+"/") {
				m.mockLib[j].Path = to + strings.TrimPrefix(e.Path, r.Path)
			}
		}
	}
	return out
}
