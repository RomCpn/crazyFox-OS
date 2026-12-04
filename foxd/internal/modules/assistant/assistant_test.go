package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crazyfox/foxd/internal/bus"
)

func TestRecommend(t *testing.T) {
	cases := []struct {
		h    Hardware
		want string
	}{
		{Hardware{RAMMB: 16000, AVX: true, AVX2: true}, "qwen3.5-4b"},
		{Hardware{RAMMB: 16000, AVX: true}, "qwen3.5-2b"}, // pas d'AVX2 : modèle moyen
		{Hardware{RAMMB: 4096, AVX: true, AVX2: true}, "qwen3.5-2b"},
		{Hardware{RAMMB: 3900}, "qwen3.5-0.8b"},
		{Hardware{RAMMB: 1990, AVX2: true}, ""},
	}
	for _, c := range cases {
		if got := Recommend(c.h); got != c.want {
			t.Errorf("%+v : %q au lieu de %q", c.h, got, c.want)
		}
	}
}

func TestCited(t *testing.T) {
	src := []Source{{N: 1}, {N: 2}, {N: 3}}
	if got := cited("Selon [2], c'est vrai.", src); len(got) != 1 || got[0].N != 2 {
		t.Fatalf("%+v", got)
	}
	if got := cited("Sans citation.", src); len(got) != 3 {
		t.Fatal("toutes les sources attendues")
	}
}

type fakeLib struct{}

func (fakeLib) SearchResults(ctx context.Context, q string, n int) []LibraryHit {
	return []LibraryHit{{Book: "Wikipédia", Title: "Renard roux", URL: "http://127.0.0.1/content/w/Renard_roux"}}
}
func (fakeLib) Article(ctx context.Context, u string) (string, string, error) {
	return "Renard roux", "Le renard roux vit en Europe.", nil
}

// Engine de test : vérifie que les extraits arrivent bien dans les messages envoyés au modèle.
type recordEngine struct {
	MockEngine
	got []Message
}

func (e *recordEngine) Chat(ctx context.Context, model string, msgs []Message, n int, onLoading func(), onDelta func(string)) (Result, error) {
	e.got = msgs
	onDelta("Il vit en Europe [1].")
	return Result{Text: "Il vit en Europe [1].", TPS: 20}, nil
}

func TestAskFlow(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models")
	_ = os.MkdirAll(models, 0o755)
	eng := &recordEngine{}
	m := New(Config{ModelsDir: models, Catalogs: []string{"../../../../catalog"}, DataDir: filepath.Join(dir, "data"),
		Settings: filepath.Join(dir, "assistant.json"), Prompts: "../../../../ai/prompts", Engine: eng, Library: fakeLib{},
		Retriever: MockRetrieval{}, Lang: func() string { return "fr" }, Fetch: MockFetch, Installed: true,
		Hardware: func() Hardware { return Hardware{RAMMB: 4096, AVX: true, AVX2: true} }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx, bus.New())
	if _, err := m.ask("", "Où vit le renard ?", Sources{ZIM: true}); err == nil {
		t.Fatal("question acceptée sans modèle installé")
	}
	if err := m.download("qwen3.5-0.8b"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && m.State().Download != nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	st := m.State()
	if st.Model != "qwen3.5-0.8b" || st.Recommended != "qwen3.5-2b" {
		t.Fatalf("modèle %q, conseillé %q", st.Model, st.Recommended)
	}
	c, err := m.ask("", "Où vit le renard ?", Sources{ZIM: true, Wiki: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && m.State().Busy != ""; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	full, err := m.load(c.ID)
	if err != nil || len(full.Turns) != 2 {
		t.Fatalf("%v %+v", err, full)
	}
	ans := full.Turns[1]
	if len(ans.Sources) != 1 || ans.Sources[0].Kind != "zim" || ans.TPS != 20 {
		t.Fatalf("sources : %+v", ans.Sources)
	}
	if eng.got[0].Role != "system" || eng.got[1].Role == "system" {
		t.Fatal("un seul message system, en tête")
	}
	sys := eng.got[0].Content
	if !strings.Contains(sys, "CrazyFox") || !strings.Contains(sys, "[1] Renard roux") || !strings.Contains(sys, "[2] Renard roux - Wikipédia") {
		t.Fatalf("messages : %+v", eng.got)
	}
	if len(m.list()) != 1 {
		t.Fatal("historique")
	}
	if _, ok := m.convPath("../../etc/passwd"); ok {
		t.Fatal("identifiant de conversation non filtré")
	}
}
