// sign-catalog : signe les catalogues de CrazyFox (ed25519).
//
//	sign-catalog -genkey keys/catalog-ed25519.key   crée la clé privée, affiche la clé publique
//	sign-catalog -key keys/catalog-ed25519.key catalog/apps.json …   écrit apps.json.sig
//	sign-catalog -verify catalog/apps.json …        vérifie avec la clé intégrée à foxd
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"

	"crazyfox/foxd/internal/catalog"
)

func main() {
	genkey := flag.String("genkey", "", "crée une clé privée dans ce fichier")
	key := flag.String("key", "", "clé privée (base64)")
	verify := flag.Bool("verify", false, "vérifie les signatures")
	pub := flag.String("pub", "", "clé publique à utiliser pour -verify (défaut : clé intégrée)")
	flag.Parse()
	switch {
	case *genkey != "":
		if _, err := os.Stat(*genkey); err == nil {
			fail("%s existe déjà", *genkey)
		}
		p, k, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		check(os.WriteFile(*genkey, []byte(base64.StdEncoding.EncodeToString(k.Seed())+"\n"), 0o600))
		fmt.Println(base64.StdEncoding.EncodeToString(p))
	case *verify:
		k := catalog.PublicKey
		if *pub != "" {
			k = *pub
		}
		for _, f := range flag.Args() {
			data, err := os.ReadFile(f)
			check(err)
			sig, err := os.ReadFile(f + ".sig")
			check(err)
			if err := catalog.VerifyWith(k, data, sig); err != nil {
				fail("%s : %v", f, err)
			}
			fmt.Println(f, ": signature valide")
		}
	case *key != "":
		b, err := os.ReadFile(*key)
		check(err)
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			fail("clé privée invalide")
		}
		k := ed25519.NewKeyFromSeed(seed)
		for _, f := range flag.Args() {
			data, err := os.ReadFile(f)
			check(err)
			if err := validate(f, data); err != nil {
				fail("%s : %v", f, err)
			}
			sig := ed25519.Sign(k, data)
			check(os.WriteFile(f+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644))
			fmt.Println(f+".sig", ": écrit")
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
}

// validate : on ne signe jamais un catalogue que foxd refuserait.
func validate(name string, data []byte) error {
	var err error
	switch {
	case strings.Contains(name, "zim-selections"):
		_, err = catalog.ParseSelections(data)
	case strings.Contains(name, "models"):
		_, err = catalog.ParseModels(data)
	default:
		_, err = catalog.ParseApps(data)
	}
	return err
}

func check(err error) {
	if err != nil {
		fail("%v", err)
	}
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "sign-catalog : "+format+"\n", a...)
	os.Exit(1)
}
