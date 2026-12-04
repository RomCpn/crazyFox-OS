package settings

import "testing"

func TestValidTarget(t *testing.T) {
	for in, want := range map[string]bool{
		"http://192.168.1.50:8096/web/index.html#!/home.html": true,
		"https://fr.wikipedia.org":                             true,
		"smb://salon/films":                                    true,
		"/home/renard/Documents":                                  true,
		"":                                                     false,
		"192.168.1.50:8096":                                   false,
		"javascript:alert(1)":                                  false,
		"file:///etc/passwd":                                   false,
		"http://":                                              false,
		"http://a\n--help":                                     false,
		"Documents/notes.txt":                                  false,
	} {
		if got := ValidTarget(in); got != want {
			t.Errorf("ValidTarget(%q) = %v, attendu %v", in, got, want)
		}
	}
}

func TestValidLinks(t *testing.T) {
	ok := Link{ID: "link-1", Name: "Films", Target: "http://192.168.1.50:8096", Icon: "site:1730000000000"}
	if !validLinks([]Link{ok, {ID: "link-2", Name: "Docs", Target: "/home/renard", Icon: "icon:folder"}}) {
		t.Fatal("raccourcis valides refusés")
	}
	for _, bad := range []Link{
		{ID: "link-1", Name: "", Target: ok.Target},
		{ID: "../x", Name: "x", Target: ok.Target},
		{ID: "link-3", Name: " x", Target: ok.Target},
		{ID: "link-3", Name: "x", Target: ok.Target, Icon: "file:/etc/passwd"},
	} {
		if validLinks([]Link{bad}) {
			t.Errorf("raccourci invalide accepté : %+v", bad)
		}
	}
	if validLinks([]Link{ok, ok}) {
		t.Error("identifiant en double accepté")
	}
}
