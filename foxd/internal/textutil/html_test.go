package textutil

import "testing"

func TestText(t *testing.T) {
	page := `<html><head><title>Glacier — Wikipédia</title><style>p{}</style></head><body><nav><p>Menu de navigation du site</p></nav>
	<p>Un <b>glacier</b> est une masse de glace<sup>[1]</sup> qui se forme par le tassement de couches de neige.</p>
	<table><tr><td><p>Tableau ignoré dans le texte extrait</p></td></tr></table>
	<p>Court</p><p>Les glaciers reculent à cause du réchauffement climatique &amp; de la baisse des chutes de neige.</p></body></html>`
	got := Text(page, 1000)
	want := "Un glacier est une masse de glace qui se forme par le tassement de couches de neige.\nLes glaciers reculent à cause du réchauffement climatique & de la baisse des chutes de neige."
	if got != want {
		t.Fatalf("%q", got)
	}
	if Title(page) != "Glacier — Wikipédia" {
		t.Fatal(Title(page))
	}
	if c := Cut("Première phrase. Seconde phrase beaucoup plus longue que prévu", 30); c != "Première phrase." {
		t.Fatalf("%q", c)
	}
}

func TestKeywords(t *testing.T) {
	if k := Keywords("Pourquoi les glaciers reculent-ils ?"); k != "glaciers reculent" {
		t.Fatalf("%q", k)
	}
	if k := Keywords("Explique-moi l'effet de serre"); k != "effet serre" {
		t.Fatalf("%q", k)
	}
}
