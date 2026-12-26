package insight

import (
	"testing"
	"time"

	"geokeep/internal/site"
	"geokeep/internal/store"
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
	if in.Visible.Low >= in.Visible.Pct || in.Visible.High <= in.Visible.Pct {
		t.Error("interval")
	}
}

func TestHostGemini(t *testing.T) {
	if h := Host(store.Citation{URL: "https://vertexaisearch.cloud.google.com/grounding-api-redirect/x", Title: "news.example"}); h != "news.example" {
		t.Error(h)
	}
}

func TestPlanWording(t *testing.T) {
	au := &site.Audit{Pages: []site.Page{{URL: "https://a.example/"}}}
	for _, id := range site.CheckIDs() {
		au.Pages[0].Checks = append(au.Pages[0].Checks, site.Check{ID: id, Status: site.Fail, Weight: 1})
	}
	for _, a := range Plan(Insight{}, au) {
		if a.Title == "" {
			t.Errorf("a check has no action wording: %+v", a)
		}
	}
}
