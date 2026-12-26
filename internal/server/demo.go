package server

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"nico/internal/netx"
	"nico/internal/site"
	"nico/internal/store"
)

// Demo creates a sample project. Every brand and site is invented and uses the
// reserved .example domain. It makes no network request.
func Demo(st *store.Store) (store.Project, error) {
	p := store.Project{ID: store.NewID(), Created: time.Now(), Demo: true, Country: "US", Industry: "software", Offer: "invoicing software",
		Brand:       store.Brand{Name: "Tallybird", Domains: []string{"tallybird.example"}},
		Competitors: []store.Brand{{Name: "Numerado", Domains: []string{"numerado.example"}}, {Name: "Payfold", Domains: []string{"payfold.example"}}, {Name: "Inkledger", Domains: []string{"inkledger.example"}}}}
	qs := []struct {
		q, tag string
		you    float64
	}{
		{"What is the best invoicing software for freelancers?", "discovery", .62},
		{"Which invoicing tools send automatic payment reminders?", "features", .74},
		{"How do small agencies track unpaid invoices?", "problem", .35},
		{"What invoicing software works in several currencies?", "features", .12},
		{"Cheapest invoicing app for a two-person business?", "price", .48},
		{"Numerado alternatives for freelancers", "comparison", .55},
		{"Is Tallybird good for invoicing?", "brand", 1},
	}
	for _, q := range qs {
		p.Prompts = append(p.Prompts, store.Prompt{Text: q.q, Tag: q.tag})
	}
	if err := p.Clean(); err != nil {
		return p, err
	}
	if err := st.SaveProject(p); err != nil {
		return p, err
	}
	rnd := rand.New(rand.NewSource(7))
	rival := []float64{.78, .52, .3}
	blurb := map[string][]string{
		"Tallybird": {"**Tallybird** is easy to set up and strong on automatic reminders.", "**Tallybird** suits solo workers, although its reporting is limited.", "**Tallybird** sends invoices and chases late payers."},
		"Numerado":  {"**Numerado** is a popular, comprehensive choice.", "**Numerado** covers invoicing and bookkeeping in one place."},
		"Payfold":   {"**Payfold** is affordable and handles several currencies.", "**Payfold** keeps things simple."},
		"Inkledger": {"**Inkledger** is flexible but slow to learn.", "**Inkledger** offers detailed templates."},
	}
	third := []string{"https://softwarepicks.example/invoicing", "https://freelanceguide.example/tools/invoicing", "https://forum.smallbiz.example/t/invoicing-advice", "https://ledgerweekly.example/reviews/invoicing-2026"}
	var as []store.Answer
	eng := []struct {
		id, model string
		lift      float64
	}{{"chatgpt", "sample", .02}, {"gemini", "sample", -.12}, {"perplexity", "sample", .1}, {"claude", "sample", .05}, {"grok", "sample", -.05}}
	for day := 27; day >= 0; day -= 3 {
		run := store.NewID()
		for _, e := range eng {
			for i, q := range p.Prompts {
				names := []string{}
				for j, c := range p.Competitors {
					if rnd.Float64() < rival[j] {
						names = append(names, c.Name)
					}
				}
				if rnd.Float64() < qs[i].you+e.lift-float64(day)*.007 || qs[i].you == 1 {
					at := rnd.Intn(len(names) + 1)
					names = append(names[:at], append([]string{"Tallybird"}, names[at:]...)...)
				}
				var b strings.Builder
				b.WriteString("Here are options people often consider:\n\n")
				cites := []store.Citation{}
				for n, name := range names {
					t := blurb[name]
					fmt.Fprintf(&b, "%d. %s\n", n+1, t[rnd.Intn(len(t))])
					if rnd.Float64() < .3 {
						h := strings.ToLower(name)
						cites = append(cites, store.Citation{URL: "https://" + h + ".example/pricing", Title: name + " pricing"})
					}
				}
				if len(names) == 0 {
					b.WriteString("A shared spreadsheet with a due date column is often enough to begin with.\n")
				}
				b.WriteString("\nCheck current prices before you decide.")
				for k, u := range third {
					if rnd.Float64() < .55-.12*float64(k) {
						cites = append(cites, store.Citation{URL: u})
					}
				}
				as = append(as, store.Answer{ID: store.NewID(), PromptID: q.ID, Prompt: q.Text, Engine: e.id, Model: e.model, At: time.Now().AddDate(0, 0, -day), Text: b.String(), Citations: cites, Source: "sample", Run: run})
			}
		}
	}
	if err := st.AddAnswers(p.ID, as...); err != nil {
		return p, err
	}
	a, err := site.Run(context.Background(), netx.Memory(http.HandlerFunc(demoSite)), site.Options{URL: "https://tallybird.example/", MaxPages: 20}, nil)
	if err != nil {
		return p, err
	}
	a.ID = store.NewID()
	return p, st.SaveAudit(p.ID, a.ID, a)
}

func demoSite(w http.ResponseWriter, r *http.Request) {
	nav := `<nav><a href="/">Home</a> <a href="/pricing">Pricing</a> <a href="/blog/late-invoices">Late invoices</a> <a href="/blog/invoice-basics">Invoice basics</a> <a href="/app">App</a> <a href="/about">About</a> <a href="/contact">Contact</a> <a href="/old-page">Integrations</a></nav>`
	page := func(head, body string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html lang="en"><head>%s</head><body>%s<main>%s</main></body></html>`, head, nav, body)
	}
	fill := strings.Repeat("Sending an invoice on the day the work ends makes it easier for a client to pay you on time and keeps your records in order. ", 9)
	switch r.URL.Path {
	case "/robots.txt":
		fmt.Fprint(w, "User-agent: *\nDisallow: /admin\n\nUser-agent: GPTBot\nDisallow: /\n\nUser-agent: PerplexityBot\nDisallow: /blog/\n\nSitemap: https://tallybird.example/sitemap.xml\n")
	case "/sitemap.xml":
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://tallybird.example/</loc></url><url><loc>https://tallybird.example/pricing</loc></url></urlset>`)
	case "/":
		page(`<title>Tallybird: invoicing for freelancers</title><meta name="description" content="Send invoices, track payments and chase late payers from one place."><link rel="canonical" href="https://tallybird.example/"><script type="application/ld+json">{"@context":"https://schema.org","@type":"Organization","name":"Tallybird"}</script>`,
			`<h1>Invoicing for freelancers</h1><p>Tallybird sends invoices and reminds clients when payment is late.</p><img src="a.png">`)
	case "/pricing":
		page(`<title>Pricing</title>`, `<h1>Pricing</h1><p>Plans start at $9 a month. Every plan has a 14 day trial.</p><table><tr><th>Solo</th><td>$9</td></tr><tr><th>Team</th><td>$19</td></tr></table>`)
	case "/blog/late-invoices":
		page(`<title>How to chase a late invoice without losing the client</title><meta name="description" content="A step by step way to chase late invoices, with wording you can copy."><meta property="article:published_time" content="2024-03-02"><meta name="author" content="R. Example"><link rel="canonical" href="https://tallybird.example/blog/late-invoices"><script type="application/ld+json">{"@context":"https://schema.org","@type":"BlogPosting","headline":"Late invoices"}</script>`,
			`<h1>How to chase a late invoice</h1><h2>When should you send the first reminder?</h2><p>Send the first reminder one working day after the due date. Keep it short, attach the invoice again and ask when payment will arrive.</p><p>`+fill+`</p><h2>What should the message say?</h2><p>State the invoice number, the amount and the new date you expect payment. Avoid apologies and avoid threats, because both slow things down.</p><p>`+fill+`</p><ul><li>First reminder after 1 day</li><li>Second after 7 days</li></ul>`)
	case "/blog/invoice-basics":
		page(`<title>Invoice basics</title>`, `<h1>Invoice basics</h1><p>`+strings.Repeat(fill, 2)+`</p><p>`+fill+`</p>`)
	case "/app":
		page(`<title>Tallybird web application</title><script src="a.js"></script><script src="b.js"></script>`, `<div id="root"></div>`)
	case "/about", "/contact":
		page(`<title>Tallybird company information</title>`, `<h1>`+strings.Trim(r.URL.Path, "/")+`</h1><p>We make invoicing software for people who work for themselves.</p>`)
	default:
		w.WriteHeader(404)
	}
}
