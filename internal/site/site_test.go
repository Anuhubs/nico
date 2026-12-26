package site

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"nico/internal/netx"
)

func TestRobots(t *testing.T) {
	r := ParseRobots("User-agent: *\nDisallow: /private\n\nUser-agent: GPTBot\nUser-agent: ClaudeBot\nDisallow: /\nAllow: /open/\n\nUser-agent: PerplexityBot\nDisallow: /*.pdf$\nDisallow:\n# x\nSitemap: https://a.example/s.xml")
	for _, c := range []struct {
		bot, path string
		want      bool
	}{
		{"OAI-SearchBot", "/", true}, {"OAI-SearchBot", "/private/x", false}, {"gptbot", "/x", false}, {"ClaudeBot", "/open/x", true},
		{"PerplexityBot", "/private", true}, {"PerplexityBot", "/a.pdf", false}, {"PerplexityBot", "/a.pdf?x", true},
	} {
		if got := r.Allowed(c.bot, c.path); got != c.want {
			t.Errorf("%s %s = %v", c.bot, c.path, got)
		}
	}
	if len(r.Sitemaps) != 1 {
		t.Error("sitemap")
	}
	if !ParseRobots("").Allowed("GPTBot", "/") {
		t.Error("empty file must allow")
	}
}

func TestParseHTML(t *testing.T) {
	u, _ := NormalizeURL("site.example/blog/")
	d, err := ParseHTML(strings.NewReader(`<html lang=en><head><title>Real</title><script type="application/ld+json">{"@graph":[{"@type":"Article","author":{"name":"Ann"},"datePublished":"2026-01-02"},{"@type":["Organization"],"sameAs":["a","b"]}]}</script></head>
	<body><nav><a href="/n">Nav words here</a></nav><svg><title>icon</title></svg><main><h1>Top</h1><h2>Why <b>so</b>?</h2><p>Because <a href="https://other.example/x">this</a>.</p><ul><li>One</li></ul><script>var x=1</script></main></body></html>`), "text/html", u)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Real" || d.Author != "Ann" || d.SameAs != 2 || len(d.SchemaTypes) != 2 {
		t.Errorf("%+v", d)
	}
	want := []Block{{"h1", "Top"}, {"h2", "Why so?"}, {"p", "Because this."}, {"li", "One"}}
	if fmt.Sprint(d.Blocks) != fmt.Sprint(want) {
		t.Errorf("blocks %v", d.Blocks)
	}
	if d.external() != 1 {
		t.Error("external links")
	}
}

func TestReview(t *testing.T) {
	good := "# Invoice reminders\n\n## How do you send an invoice reminder?\n\nSend an invoice reminder one day after the due date, attach the invoice again and ask when the payment will arrive in your account.\n\n"
	r := ReviewDoc(ParseText(good), "How do I send an invoice reminder?")
	if len(r.Missing) != 0 || r.Best[0].Match != 100 {
		t.Errorf("%+v", r)
	}
	r2 := ReviewDoc(ParseText("# Cats\n\nCats sleep for most of the day."), "How do I send an invoice reminder?")
	if r2.Score >= r.Score || len(r2.Missing) != 3 {
		t.Errorf("unrelated text scored %d vs %d, missing %v", r2.Score, r.Score, r2.Missing)
	}
	ReviewDoc(ParseText(""), "") // must not panic
	if n := Words("東京都の天気 is fine"); n != 5 {
		t.Errorf("words = %d", n)
	}
}

func TestCrawl(t *testing.T) {
	hits := map[string]int{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "User-agent: *\nDisallow: /secret\nUser-agent: OAI-SearchBot\nDisallow: /")
		case "/":
			fmt.Fprint(w, `<title>Home</title><body><a href="/a#x">a</a><a href="/a/">a</a><a href="/secret">s</a><a href="/gone">g</a><a href="https://else.example/">e</a><a href="/f.pdf">p</a>`)
		case "/a":
			fmt.Fprint(w, `<title>A</title><meta name=robots content=noindex><div id=root></div><script src=1></script><script src=2></script>`)
		default:
			w.WriteHeader(404)
		}
	})
	a, err := Run(context.Background(), netx.Memory(h), Options{URL: "https://t.example", MaxPages: 10}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Pages) != 3 || a.Skipped != 1 || hits["/secret"] != 0 || hits["/a"]+hits["/a/"] != 1 {
		t.Fatalf("pages %d skipped %d hits %v", len(a.Pages), a.Skipped, hits)
	}
	for _, p := range a.Pages {
		got := map[string]Status{}
		for _, c := range p.Checks {
			got[c.ID] = c.Status
		}
		switch p.path {
		case "/a":
			if got["index"] != Fail || got["rendered"] != Fail || got["robots"] == Pass {
				t.Errorf("/a: %v", got)
			}
		case "/gone":
			if p.Score != 0 {
				t.Error("missing page scored above 0")
			}
		}
	}
	if a.Bots[0].Token != "OAI-SearchBot" || a.Bots[0].Allowed || !a.Bots[0].Named {
		t.Error("bot table")
	}
}

func TestActionWording(t *testing.T) {
	for id, d := range defs {
		if d.todo == "" && id != "status" && id != "coverage" && id != "readable" && id != "site_llms" {
			t.Errorf("%s has no action wording", id)
		}
	}
}
