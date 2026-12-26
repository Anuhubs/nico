// Package site crawls a website and grades how easily AI search tools can
// reach, read and quote it.
package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"geokeep/internal/netx"
)

const userAgent = "Mozilla/5.0 (compatible; GeoKeep/1.0; self-hosted site audit)"
const maxBody = 5 << 20

type Page struct {
	URL     string   `json:"url"`
	Status  int      `json:"status"`
	Title   string   `json:"title"`
	Desc    string   `json:"description"`
	Words   int      `json:"words"`
	Score   int      `json:"score"`
	Checks  []Check  `json:"checks"`
	Schema  []string `json:"schema"`
	Error   string   `json:"error,omitempty"`
	path    string
	xRobots string
	doc     *Doc
}

type BotAccess struct {
	Bot
	Allowed bool `json:"allowed"` // homepage
	Named   bool `json:"named"`
}

type Audit struct {
	ID         string         `json:"id"`
	URL        string         `json:"url"`
	At         time.Time      `json:"at"`
	Score      int            `json:"score"`
	Categories map[string]int `json:"categories"`
	Bots       []BotAccess    `json:"bots"`
	Site       []Check        `json:"site"`
	Pages      []Page         `json:"pages"`
	Skipped    int            `json:"skipped"` // disallowed by robots.txt
	Notes      []string       `json:"notes"`
}

type Options struct {
	URL      string
	MaxPages int
	ProbeUA  bool // also request the homepage using AI crawler names, to spot firewall blocks
}

type Progress func(done, total int, note string)

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

type fetched struct {
	status int
	final  *url.URL
	header http.Header
	body   []byte
}

func get(ctx context.Context, c *http.Client, u, ua string) (*fetched, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := netx.ReadAll(resp.Body, maxBody)
	if err != nil {
		return nil, err
	}
	return &fetched{resp.StatusCode, resp.Request.URL, resp.Header, b}, nil
}

// NormalizeURL accepts what people type, such as "example.com".
func NormalizeURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("enter a web address such as https://example.com")
	}
	if u.Path == "" {
		u.Path = "/"
	}
	u.Fragment, u.User = "", nil
	return u, nil
}

// FetchDoc loads one page for the content checker.
func FetchDoc(ctx context.Context, c *http.Client, raw string) (*Doc, error) {
	u, err := NormalizeURL(raw)
	if err != nil {
		return nil, err
	}
	f, err := get(ctx, c, u.String(), userAgent)
	if err != nil {
		return nil, err
	}
	if f.status != 200 {
		return nil, fmt.Errorf("the page returned HTTP status %d", f.status)
	}
	d, err := ParseHTML(bytes.NewReader(f.body), f.header.Get("Content-Type"), f.final)
	if err == nil && d.Canonical == "" {
		d.Canonical = f.final.String()
	}
	return d, err
}

// Run crawls and grades a site.
func Run(ctx context.Context, c *http.Client, o Options, progress Progress) (*Audit, error) {
	start, err := NormalizeURL(o.URL)
	if err != nil {
		return nil, err
	}
	if o.MaxPages < 1 {
		o.MaxPages = 25
	}
	if o.MaxPages > 500 {
		o.MaxPages = 500
	}
	if progress == nil {
		progress = func(int, int, string) {}
	}
	progress(0, o.MaxPages, "Opening the homepage")
	home, err := get(ctx, c, start.String(), userAgent)
	if err != nil {
		return nil, fmt.Errorf("could not open %s: %w", start, err)
	}
	start = home.final
	a := &Audit{URL: start.String(), At: time.Now(), Notes: []string{}, Site: []Check{}, Pages: []Page{}}
	origin := &url.URL{Scheme: start.Scheme, Host: start.Host, Path: "/"}
	ref := func(p string) string { u, _ := origin.Parse(p); return u.String() }

	var rb Robots
	rf, err := get(ctx, c, ref("/robots.txt"), userAgent)
	switch {
	case err != nil:
		rb = ParseRobots("")
		a.Notes = append(a.Notes, "robots.txt could not be fetched, so crawler rules are unknown: "+err.Error())
	case rf.status >= 500:
		rb = ParseRobots("User-agent: *\nDisallow: /")
		a.Notes = append(a.Notes, fmt.Sprintf("robots.txt returned status %d. Crawlers treat that as \"keep out of the whole site\".", rf.status))
	case rf.status == 200 && !looksHTML(rf):
		rb = ParseRobots(string(rf.body))
	default:
		rb = ParseRobots("")
	}
	for _, b := range Bots {
		a.Bots = append(a.Bots, BotAccess{b, rb.Allowed(b.Token, start.Path), rb.Named(b.Token)})
	}

	progress(0, o.MaxPages, "Reading the sitemap")
	smURLs, smFound := sitemap(ctx, c, rb.Sitemaps, ref("/sitemap.xml"), o.MaxPages*4)

	// The homepage was already fetched; crawl outwards from there.
	host := hostOf(start.String())
	seen := map[string]bool{key(start): true}
	var queue []*url.URL
	push := func(raw string) {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || hostOf(raw) != host || skipExt[strings.ToLower(path.Ext(u.Path))] {
			return
		}
		u.Fragment = ""
		if u.Path == "" {
			u.Path = "/"
		}
		if k := key(u); !seen[k] {
			seen[k] = true
			queue = append(queue, u)
		}
	}
	pages := []Page{}
	addPage := func(p Page) {
		pages = append(pages, p)
		if p.doc != nil {
			for _, l := range p.doc.Links {
				push(l.URL)
			}
		}
	}
	now := time.Now()
	addPage(makePage(start, home, nil, rb, now))
	for _, u := range smURLs {
		push(u)
	}

	mayFetch := func(u *url.URL) bool { return rb.Allowed("GeoKeep", u.RequestURI()) }
	for len(queue) > 0 && len(pages) < o.MaxPages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var batch []*url.URL
		for len(queue) > 0 && len(batch) < 4 && len(pages)+len(batch) < o.MaxPages {
			u := queue[0]
			queue = queue[1:]
			if !mayFetch(u) {
				a.Skipped++
				continue
			}
			batch = append(batch, u)
		}
		res := make([]*Page, len(batch))
		var wg sync.WaitGroup
		for i, u := range batch {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f, err := get(ctx, c, u.String(), userAgent)
				if err == nil && hostOf(f.final.String()) != host {
					return // redirected to another site
				}
				if err == nil && f.status == 200 && !looksHTML(f) {
					return // a PDF, feed or image
				}
				p := makePage(u, f, err, rb, now)
				res[i] = &p
			}()
		}
		wg.Wait()
		for _, p := range res {
			if p == nil {
				continue
			}
			if p.URL != "" && p.Status == 200 { // two addresses can redirect to one page
				dup := false
				for _, q := range pages {
					dup = dup || q.URL == p.URL
				}
				if dup {
					continue
				}
			}
			addPage(*p)
		}
		total := len(pages) + len(queue)
		if total > o.MaxPages {
			total = o.MaxPages
		}
		progress(len(pages), total, "Reading pages")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a.siteChecks(ctx, c, o, pages, smFound, len(smURLs), ref)
	a.Pages = pages
	a.score()
	return a, nil
}

func looksHTML(f *fetched) bool {
	ct := strings.ToLower(f.header.Get("Content-Type"))
	if ct == "" {
		ct = http.DetectContentType(f.body)
	}
	return strings.Contains(ct, "html")
}

func key(u *url.URL) string {
	p := strings.TrimSuffix(u.EscapedPath(), "/")
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(k, "utm_") || k == "ref" || k == "gclid" || k == "fbclid" {
			q.Del(k)
		}
	}
	return p + "?" + q.Encode()
}

var skipExt = map[string]bool{}

func init() {
	for _, e := range strings.Fields(".jpg .jpeg .png .gif .webp .avif .svg .ico .css .js .mjs .json .xml .pdf .zip .gz .mp4 .webm .mp3 .woff .woff2 .ttf .doc .docx .xls .xlsx .ppt .pptx .dmg .exe .csv .txt .rss .atom") {
		skipExt[e] = true
	}
}

func makePage(u *url.URL, f *fetched, err error, rb Robots, now time.Time) Page {
	p := Page{URL: u.String(), path: u.RequestURI(), Checks: []Check{}, Schema: []string{}}
	if err != nil {
		p.Error = err.Error()
		p.Checks = append(p.Checks, mk("status", Fail, err.Error()))
		return p
	}
	p.Status, p.URL, p.path = f.status, f.final.String(), f.final.RequestURI()
	p.xRobots = strings.Join(f.header.Values("X-Robots-Tag"), ",")
	if f.status == 200 {
		if d, err := ParseHTML(bytes.NewReader(f.body), f.header.Get("Content-Type"), f.final); err == nil {
			canon := d.Canonical
			if canon == "" {
				d.Canonical = p.URL // so that links to itself do not count as outside sources
			}
			p.doc = d
			p.Title, p.Desc, p.Words = d.Title, d.Description, d.WordCount()
			p.Schema = append(p.Schema, d.SchemaTypes...)
			if hostOf(d.Canonical) == "" {
				d.Canonical = p.URL
			}
			cs := pageChecks(&p, d, rb, now)
			for i := range cs {
				if cs[i].ID == "canonical" && canon == "" {
					cs[i] = mk("canonical", Warn, "None found")
				}
			}
			p.Checks = cs
			p.Score = Score(cs)
			return p
		}
	}
	p.Checks = pageChecks(&p, nil, rb, now)
	return p
}

// sitemap reads sitemap files and returns page addresses.
func sitemap(ctx context.Context, c *http.Client, named []string, fallback string, max int) ([]string, bool) {
	todo := named
	if len(todo) == 0 {
		todo = []string{fallback}
	}
	var out []string
	found := false
	for n := 0; len(todo) > 0 && n < 8 && len(out) < max; n++ {
		u := todo[0]
		todo = todo[1:]
		f, err := get(ctx, c, u, userAgent)
		if err != nil || f.status != 200 {
			continue
		}
		body := f.body
		if bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
			zr, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				continue
			}
			body, _ = netx.ReadAll(zr, 4*maxBody)
		}
		dec := xml.NewDecoder(bytes.NewReader(body))
		dec.Strict = false
		inIndex := false
		for {
			t, err := dec.Token()
			if err != nil { // end of file, or damaged XML: keep what was read
				break
			}
			el, ok := t.(xml.StartElement)
			if !ok {
				continue
			}
			switch el.Name.Local {
			case "sitemapindex":
				inIndex, found = true, true
			case "urlset":
				found = true
			case "loc":
				var s string
				if el.Name.Space != "" && strings.Contains(el.Name.Space, "image") {
					continue
				}
				if dec.DecodeElement(&s, &el) == nil {
					if s = strings.TrimSpace(s); inIndex {
						todo = append(todo, s)
					} else if len(out) < max {
						out = append(out, s)
					}
				}
			}
		}
	}
	return out, found
}

var probes = []struct{ token, ua string }{
	{"OAI-SearchBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot)"},
	{"PerplexityBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)"},
	{"Claude-SearchBot", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; Claude-SearchBot/1.0; +https://www.anthropic.com)"},
}

func (a *Audit) siteChecks(ctx context.Context, c *http.Client, o Options, pages []Page, smFound bool, smCount int, ref func(string) string) {
	add := func(id string, s Status, f string, v ...any) {
		a.Site = append(a.Site, mk(id, s, fmt.Sprintf(f, v...)))
	}
	if smFound {
		add("site_sitemap", Pass, "Found, listing %d or more pages", smCount)
	} else {
		add("site_sitemap", Fail, "No readable sitemap at the usual address or in robots.txt")
	}
	org, same := false, 0
	about, contact := false, false
	titles := map[string]int{}
	broken := []string{}
	for _, p := range pages {
		if p.Status != 200 {
			broken = append(broken, p.URL)
		}
		if p.Title != "" {
			titles[p.Title]++
		}
		if p.doc == nil {
			continue
		}
		for _, t := range p.Schema {
			if t == "Organization" || t == "LocalBusiness" || t == "Corporation" || t == "OnlineStore" || t == "OnlineBusiness" {
				org = true
				if p.doc.SameAs > same {
					same = p.doc.SameAs
				}
			}
		}
		for _, l := range p.doc.Links {
			s := strings.ToLower(l.URL + " " + l.Text)
			about = about || strings.Contains(s, "about") || strings.Contains(s, "company")
			contact = contact || strings.Contains(s, "contact")
		}
	}
	add("site_org", grade(org && same > 0, org), "%s", map[bool]string{true: fmt.Sprintf("Found, with %d sameAs profile links", same), false: "None found"}[org])
	add("site_about", grade(about && contact, about || contact), "About: %s. Contact: %s", yes(about), yes(contact))
	dup := 0
	for _, n := range titles {
		if n > 1 {
			dup += n
		}
	}
	add("site_titles", grade(dup == 0, dup*10 <= len(pages)), "%d of %d pages share a title with another page", dup, len(pages))
	if len(broken) == 0 {
		add("site_broken", Pass, "All %d pages loaded", len(pages))
	} else {
		show := broken
		if len(show) > 5 {
			show = show[:5]
		}
		add("site_broken", grade(false, len(broken)*20 <= len(pages)), "%d failed: %s", len(broken), strings.Join(show, ", "))
	}
	if f, err := get(ctx, c, ref("/llms.txt"), userAgent); err == nil && f.status == 200 && !looksHTML(f) {
		add("site_llms", Pass, "Found")
	} else {
		add("site_llms", NA, "Not found. This is optional: no major AI company has confirmed that it uses llms.txt")
	}
	if o.ProbeUA {
		var refused []string
		for _, p := range probes {
			f, err := get(ctx, c, a.URL, p.ua)
			if err != nil || f.status == 401 || f.status == 403 || f.status == 429 || f.status == 503 {
				refused = append(refused, p.token)
			}
		}
		if len(refused) == 0 {
			add("site_botwall", Pass, "Requests carrying AI crawler names were answered")
		} else {
			add("site_botwall", Warn, "Refused requests named %s. Some firewalls let the real crawler in by checking its IP address, so confirm in your firewall's log", strings.Join(refused, ", "))
		}
	}
}

func yes(b bool) string {
	if b {
		return "found"
	}
	return "not found"
}

func (a *Audit) score() {
	sort.SliceStable(a.Pages, func(i, j int) bool { return a.Pages[i].Score < a.Pages[j].Score })
	cat := map[string][]Check{}
	for _, c := range a.Site {
		cat[c.Category] = append(cat[c.Category], c)
	}
	sum := 0
	pageCat := map[string][]int{}
	for _, p := range a.Pages {
		sum += p.Score
		by := map[string][]Check{}
		for _, c := range p.Checks {
			if c.Status != NA {
				by[c.Category] = append(by[c.Category], c)
			}
		}
		for k, cs := range by {
			pageCat[k] = append(pageCat[k], Score(cs))
		}
	}
	pages := 0
	if len(a.Pages) > 0 {
		pages = sum / len(a.Pages)
	}
	// Pages carry 70% of the score, site-wide checks 30%.
	a.Score = (pages*70 + Score(a.Site)*30 + 50) / 100
	a.Categories = map[string]int{}
	for _, k := range []string{catAccess, catStructure, catEvidence, catIdentity} {
		t, n := 0, 0
		for _, s := range pageCat[k] {
			t += s
			n++
		}
		switch {
		case n > 0 && len(cat[k]) > 0:
			a.Categories[k] = (t/n*70 + Score(cat[k])*30 + 50) / 100
		case n > 0:
			a.Categories[k] = t / n
		case len(cat[k]) > 0:
			a.Categories[k] = Score(cat[k])
		}
	}
}
