package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SSML de speech-dispatcher : balises retirées, entités décodées, repères rattachés à la phrase qui suit.
func TestSegments(t *testing.T) {
	// Orca : un repère avant chaque mot ; les phrases restent entières, chaque repère garde sa place.
	got := segments(`<speak><mark name="0:7"/>Bonjour <mark name="8:1"/>&amp; <mark name="10:10"/>bienvenue. <mark name="21:4"/>Menu, 3 éléments.<mark name="__end"/></speak>`)
	want := []segment{
		{text: "Bonjour & bienvenue.", marks: []mark{{"0:7", 0}, {"8:1", 8}, {"10:10", 10}}},
		{text: "Menu, 3 éléments.", marks: []mark{{"21:4", 0}, {"__end", len("Menu, 3 éléments.")}}},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v", got)
	}
	if got := segments(`<speak><mark name="a"/></speak>`); fmt.Sprint(got) != fmt.Sprint([]segment{{marks: []mark{{"a", 0}}}}) {
		t.Fatalf("%v", got)
	}
	// Phrase trop longue : coupée à une virgule, jamais au milieu d'un caractère.
	long := strings.Repeat("é", 100) + ", " + strings.Repeat("à", 120)
	for _, s := range sentences(long) {
		if len(s) > maxSegment || !strings.HasPrefix(s, "é") && !strings.HasPrefix(s, "à") {
			t.Fatalf("morceau %q", s)
		}
	}
}

func wav(rate int, samples ...int16) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF\x00\x00\x00\x00WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(samples)*2))
	binary.Write(&b, binary.LittleEndian, samples)
	return b.Bytes()
}

func TestParseWAV(t *testing.T) {
	p, err := parseWAV(wav(22050, 1, -2, 3))
	if err != nil || p.rate != 22050 || len(p.data) != 6 {
		t.Fatalf("%v %+v", err, p)
	}
	// espeak-ng sur un tube : taille des données fictive.
	b := wav(22050, 5, 6)
	binary.LittleEndian.PutUint32(b[40:], 0x7fffffff)
	if p, err := parseWAV(b); err != nil || len(p.data) != 4 {
		t.Fatalf("taille fictive : %v %+v", err, p)
	}
}

func TestVoices(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fr_FR-upmc-medium.onnx"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "fr_FR-upmc-medium.onnx.json"), []byte(`{"audio":{"sample_rate":22050},"language":{"code":"fr_FR"},"speaker_id_map":{"pierre":1,"jessica":0}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "en_GB-cori-medium.onnx"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "en_GB-cori-medium.onnx.json"), []byte(`{"audio":{"sample_rate":22050},"language":{"code":"en_GB"}}`), 0o644)
	vs := findVoices(dir)
	if len(vs) != 3 || vs[0].Name != "Cori" || vs[1].Name != "Jessica" || vs[2].Name != "Pierre" || vs[2].Speaker != 1 {
		t.Fatalf("%+v", vs)
	}
	if v := pick(vs, "fr", "", "pierre"); v.Name != "Pierre" {
		t.Fatalf("réglage : %s", v.Name)
	}
	if v := pick(vs, "fr-FR", "Cori", ""); v.Name != "Jessica" { // voix d'une autre langue : ignorée
		t.Fatalf("autre langue : %s", v.Name)
	}
	if v := pick(vs, "en", "", "pierre"); v.Name != "Cori" {
		t.Fatalf("anglais : %s", v.Name)
	}
	if pick(vs, "de", "", "") != nil {
		t.Fatal("allemand : espeak-ng attendu")
	}
}

// Dialogue complet avec un faux speech-dispatcher : initialisation, voix, réglages, message lu (espeak-ng
// simulé), son échappé, fin ; puis un message interrompu.
func TestProtocol(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "son.wav"), wav(16000, 10, 0x7d, 0x0a, 4), 0o644)
	fake := filepath.Join(dir, "espeak-ng")
	os.WriteFile(fake, []byte("#!/bin/sh\ncase \"$*\" in *lent*) sleep 5;; esac\ncat "+filepath.Join(dir, "son.wav")+"\n"), 0o755)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	m := &module{out: bufio.NewWriter(outW), volume: 100, lang: "de", eng: newEngine("/absent", fake)}
	go func() { m.run(bufio.NewReader(inR)); outW.Close() }()
	out := bufio.NewReader(outR)
	expect := func(want ...string) {
		t.Helper()
		for _, w := range want {
			done := make(chan string, 1)
			go func() { l, _ := out.ReadString('\n'); done <- strings.TrimSuffix(l, "\n") }()
			select {
			case got := <-done:
				if got != w {
					t.Fatalf("attendu %q, reçu %q", w, got)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("attendu %q : rien", w)
			}
		}
	}
	say := func(s string) { io.WriteString(inW, s) }

	say("INIT\n")
	expect("299-CrazyFox : 0 voix Piper", "299 OK LOADED SUCCESSFULLY")
	say("AUDIO\naudio_output_method=server\n.\n")
	expect("207 OK RECEIVING AUDIO SETTINGS", "203 OK AUDIO INITIALIZED")
	say("SET\nrate=0\nlanguage=de\nsynthesis_voice=NULL\n.\n")
	expect("203 OK RECEIVING SETTINGS", "203 OK SETTINGS RECEIVED")
	say("SPEAK\n<speak>Hallo.</speak>\n.\n")
	expect("202 OK RECEIVING MESSAGE", "200 OK SPEAKING", "701 BEGIN", "705-bits=16", "705-num_channels=1",
		"705-sample_rate=16000", "705-num_samples=4", "705-big_endian=0")
	raw, _ := out.ReadBytes('\n') // « 705-AUDIO\0 » puis les octets échappés jusqu'au saut de ligne
	wantRaw := append([]byte("705-AUDIO\x00"), 0x7d, 0x2a, 0, 0x7d, 0x5d, 0, 0x7d, 0x2a, 0, 4, 0, '\n')
	if !bytes.Equal(raw, wantRaw) {
		t.Fatalf("son : %q", raw)
	}
	expect("705 AUDIO", "702 END")

	say("SPEAK\nlent\n.\n")
	expect("202 OK RECEIVING MESSAGE", "200 OK SPEAKING")
	say("STOP\n")
	expect("703 STOP")
	say("QUIT\n")
	expect("210 OK QUIT")
}
