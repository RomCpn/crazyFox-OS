package sysconf

import "testing"

// Variante inconnue retirée, par disposition ; disposition inconnue : variante retirée aussi.
func TestCleanVariants(t *testing.T) {
	cases := map[[2]string]string{
		{"zz", ""}:             "",
		{"zz", "foo"}:          "",
		{"zz,yy", "foo,"}:      "",
		{"zz,yy", ",bar"}:      "",
		{"zz,yy,xx", ",,"}:     "",
		{"zz,yy", "foo,bar,x"}: "",
	}
	for in, want := range cases {
		if got := cleanVariants(in[0], in[1]); got != want {
			t.Errorf("cleanVariants(%q, %q) = %q ; attendu %q", in[0], in[1], got, want)
		}
	}
}
