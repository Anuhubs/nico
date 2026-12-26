package insight

import (
	"testing"
	"time"

	"nico/internal/store"
)

func b(n string, al ...string) store.Brand { return store.Brand{Name: n, Aliases: al} }

func TestFind(t *testing.T) {
	brands := []store.Brand{b("Acme", "Acme CRM"), b("Acme Pay"), withExact(b("Bolt", "=Bolt")), b("楽天")}
	for text, want := range map[string]int{
		"Acme's tool is fine": 1, "acmeology": 0, "Try Acme Pay": 1, "a bolt of cloth": 0, "Bolt, then": 1, "私は楽天で買う": 1, "ACME CRM and acme": 2, "": 0,
	} {
		if got := len(find(text, brands)); got != want {
			t.Errorf("%q: %d hits, want %d", text, got, want)
		}
	}
	if h := find("Try Acme Pay", brands); h[0].brand != 1 {
		t.Error("the longer name must win")
	}
}

func TestBuild(t *testing.T) {
	p := store.Project{Brand: store.Brand{Name: "Acme", Domains: []string{"acme.example"}}, Competitors: []store.Brand{b("Zed")},
		Prompts: []store.Prompt{{ID: "1", Text: "Best tool?"}, {ID: "2", Text: "Is Acme good?"}}}
	now := time.Now()
	mk := func(pid, q, text string, urls ...string) store.Answer {
		a := store.Answer{ID: "x", PromptID: pid, Prompt: q, Engine: "e", At: now, Text: text}
		for _, u := range urls {
			a.Citations = append(a.Citations, store.Citation{URL: u})
		}
		return a
	}
	in := Build(p, []store.Answer{
		mk("1", "Best tool?", "Zed is great. Acme is not reliable and slow.", "https://www.acme.example/x", "https://list.example/"),
		mk("1", "Best tool?", "Use Zed ([source](https://acme.example/y))", "https://list.example/"),
		mk("1", "Best tool?", "Nothing"),
		mk("2", "Is Acme good?", "Acme is excellent"),
	}, Filter{})
	if in.Answers != 3 || in.Branded != 1 || in.Visible.Hits != 1 || in.Visible.N != 3 {
		t.Fatalf("branded questions must not count: %+v", in.Visible)
	}
	if in.AvgRank != 2 || in.Cited.Hits != 1 || in.Cited.N != 2 {
		t.Errorf("rank %v cited %+v", in.AvgRank, in.Cited)
	}
	if in.Share < 33 || in.Share > 34 {
		t.Errorf("share %v", in.Share)
	}
	if in.Tone["negative"] != 1 || in.Tone["positive"] != 1 {
		t.Errorf("tone %v", in.Tone)
	}
	if s := in.Sources[0]; s.Host != "list.example" || s.Gap != 1 || s.Answers != 2 {
		t.Errorf("source %+v", s)
	}
	if r := in.Prompts[0].Rivals; len(r) != 1 || r[0] != "Zed" {
		t.Errorf("rivals %v", r)
	}
	// Graded 90 of 100 (named second, own site cited), 0 of 100 and 0 of 80.
	if in.Score < 29.99 || in.Score > 30.01 {
		t.Errorf("score %v, want 30", in.Score)
	}
	if in.Visible.Low >= in.Visible.Pct || in.Visible.High <= in.Visible.Pct {
		t.Error("interval")
	}
}

func TestHostGemini(t *testing.T) {
	if h := Host(store.Citation{URL: "https://vertexaisearch.cloud.google.com/grounding-api-redirect/x", Title: "news.example"}); h != "news.example" {
		t.Error(h)
	}
}

func TestRunsAndPoints(t *testing.T) {
	if g, m := points(1, false, false, false); g != m {
		t.Error("a sole brand named without sources must get full marks")
	}
	if g, _ := points(9, false, true, true); g != 55 {
		t.Error("late position", g)
	}
	p := store.Project{Brand: b("Acme"), Prompts: []store.Prompt{{ID: "1", Text: "q"}}}
	now := time.Now()
	in := Build(p, []store.Answer{
		{PromptID: "1", Engine: "x", Run: "old", At: now.Add(-time.Hour), Text: "none"},
		{PromptID: "1", Engine: "x", Run: "new", At: now, Text: "Acme"},
		{PromptID: "1", Engine: "y", Run: "new", At: now, Text: "none"},
	}, Filter{Run: "new"})
	if len(in.Runs) != 2 || in.Runs[0].ID != "new" || in.Runs[0].Score != 50 || in.Runs[1].Score != 0 {
		t.Errorf("runs %+v", in.Runs)
	}
	if in.Score != 50 || in.Answers != 2 || in.Prompts[0].Engines["x"].Score != 100 || in.Prompts[0].Engines["y"].Score != 0 {
		t.Errorf("filtered %+v", in)
	}
}
