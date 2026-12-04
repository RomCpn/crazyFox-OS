package helper

import "slices"

// LoginLook : apparence de l'écran de connexion (LoginLookFile), reprise du dernier compte dont la session
// a appliqué ses réglages : thème effectif, accent et taille du texte.
type LoginLook struct {
	Theme     string  `json:"theme"`
	Accent    string  `json:"accent"`
	TextScale float64 `json:"text_scale"`
}

// Valid : valeurs connues du shell (mêmes listes que les réglages ; thème déjà résolu, jamais « auto »).
func (l LoginLook) Valid() bool {
	return slices.Contains([]string{"light", "dark", "contrast"}, l.Theme) &&
		slices.Contains([]string{"fox", "forest", "ocean", "berry", "slate", "violet"}, l.Accent) &&
		l.TextScale >= 1 && l.TextScale <= 2
}
