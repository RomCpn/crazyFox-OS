package storage

import (
	"archive/zip"
	"bytes"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"crazyfox/foxd/internal/osutil"
)

// Modèles de documents (dossier Modèles, XDG_TEMPLATES_DIR) : Thunar les propose dans « Créer un
// document ». Un fichier texte vide toujours (Mousepad), et ceux de LibreOffice tant qu'il est installé.
// Chaque modèle n'est posé qu'une fois (marque templates-added) : un modèle supprimé par l'utilisateur ne
// revient pas. Logiciel désinstallé : son modèle est retiré s'il n'a pas été modifié, et reviendra avec lui.

type template struct {
	key     string
	names   map[string]string // nom du fichier par langue (fr, en)
	needs   string            // fichier .desktop qui doit exister (vide : toujours)
	content func() []byte
}

var templates = []template{
	{key: "txt", names: map[string]string{"fr": "Fichier texte.txt", "en": "Text file.txt"}, content: func() []byte { return nil }},
	{key: "odt", names: map[string]string{"fr": "Document texte.odt", "en": "Text document.odt"}, needs: "libreoffice-writer.desktop",
		content: func() []byte { return odf("text", `<office:text><text:p/></office:text>`) }},
	{key: "ods", names: map[string]string{"fr": "Classeur.ods", "en": "Spreadsheet.ods"}, needs: "libreoffice-calc.desktop",
		content: func() []byte {
			return odf("spreadsheet", `<office:spreadsheet><table:table table:name="1"><table:table-row><table:table-cell/></table:table-row></table:table></office:spreadsheet>`)
		}},
	{key: "odp", names: map[string]string{"fr": "Présentation.odp", "en": "Presentation.odp"}, needs: "libreoffice-impress.desktop",
		content: func() []byte {
			return odf("presentation", `<office:presentation><draw:page draw:name="1" draw:master-page-name="Default"/></office:presentation>`)
		}},
}

// odf : document OpenDocument vide (mimetype en premier et sans compression, comme l'exige le format).
func odf(kind, body string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	mime := "application/vnd.oasis.opendocument." + kind
	// mimetype : écrit tel quel (CreateRaw), sans descripteur de données, que LibreOffice refuse ici.
	w, _ := z.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(mime)),
		CompressedSize64: uint64(len(mime)), UncompressedSize64: uint64(len(mime))})
	_, _ = w.Write([]byte(mime))
	w, _ = z.Create("META-INF/manifest.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.3">
 <manifest:file-entry manifest:full-path="/" manifest:version="1.3" manifest:media-type="` + mime + `"/>
 <manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>
</manifest:manifest>
`))
	w, _ = z.Create("content.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" office:version="1.3"><office:body>` + body + `</office:body></office:document-content>
`))
	_ = z.Close()
	return buf.Bytes()
}

// EnsureTemplates pose ou retire les modèles selon les logiciels installés. appDirs : dossiers
// « applications » où chercher les .desktop ; lang : langue des noms de fichiers (fr par défaut).
func EnsureTemplates(configHome, home, lang string, appDirs []string) error {
	dir := userDirs(configHome, home)["XDG_TEMPLATES_DIR"]
	if dir == "" {
		return nil // pas de dossier Modèles (ou réglé sur le dossier personnel)
	}
	mark := filepath.Join(configHome, "crazyfox", "templates-added")
	b, _ := os.ReadFile(mark)
	added := strings.Fields(string(b))
	has := func(desktop string) bool {
		for _, d := range appDirs {
			if _, err := os.Stat(filepath.Join(d, desktop)); err == nil {
				return true
			}
		}
		return false
	}
	changed := false
	for _, tp := range templates {
		name := tp.names[lang]
		if name == "" {
			name = tp.names["fr"]
		}
		path := filepath.Join(dir, name)
		ok := tp.needs == "" || has(tp.needs)
		done := slices.Contains(added, tp.key)
		switch {
		case ok && !done:
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				if err := osutil.WriteFile(path, tp.content(), 0o644); err != nil {
					return err
				}
			}
			added, changed = append(added, tp.key), true
		case !ok && done:
			// Logiciel retiré : modèle enlevé s'il est encore tel quel (vide pour le texte).
			if cur, err := os.ReadFile(path); err == nil && (bytes.Equal(cur, tp.content()) || tp.key != "txt" && isOurODF(cur)) {
				_ = os.Remove(path)
			}
			added = slices.DeleteFunc(added, func(k string) bool { return k == tp.key })
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return osutil.WriteFile(mark, []byte(strings.Join(added, "\n")+"\n"), 0o644)
}

// isOurODF : modèle vide de CrazyFox (zip identique à part les dates) : un document enregistré par
// LibreOffice contient styles.xml, absent des nôtres.
func isOurODF(b []byte) bool {
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return false
	}
	for _, f := range r.File {
		if f.Name == "styles.xml" {
			return false
		}
	}
	return len(r.File) == 3
}
