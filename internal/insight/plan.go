package insight

import (
	"fmt"
	"sort"
	"strings"

	"geokeep/internal/site"
)

// Action is one item of the to-do list.
type Action struct {
	Priority string   `json:"priority"` // high, medium, low
	Area     string   `json:"area"`
	Title    string   `json:"title"`
	Why      string   `json:"why"`
	Fix      string   `json:"fix"`
	Basis    string   `json:"basis"`
	Where    []string `json:"where"`
	points   float64
}

// todo words each failed check as something to do.
var todo = map[string]string{
	"robots": "Let AI search crawlers in", "index": "Allow pages to be indexed and quoted", "rendered": "Show page text without JavaScript", "https": "Serve every page over HTTPS",
	"title": "Write clearer page titles", "desc": "Write meta descriptions", "h1": "Use one main heading per page", "headings": "Break pages up with subheadings",
	"questions": "Use real questions as subheadings", "answerfirst": "Open each section with a direct answer", "scannable": "Add lists or tables", "paragraphs": "Shorten long paragraphs",
	"stats": "Add specific numbers", "sources": "Link to your sources", "quotes": "Add quotations", "fresh": "Show and maintain page dates", "author": "Name the author",
	"depth": "Expand or merge thin pages", "schema": "Add structured data", "canonical": "Add canonical addresses", "lang": "Declare the page language", "alt": "Describe your images",
	"site_sitemap": "Publish a sitemap", "site_org": "Complete your Organization markup", "site_about": "Add about and contact pages", "site_titles": "Give each page its own title",
	"site_broken": "Fix broken pages", "site_botwall": "Check that your firewall lets AI crawlers in",
}

// Plan ranks what to do next, from the newest audit and the collected answers.
func Plan(in Insight, au *site.Audit) []Action {
	out := []Action{}
	if au != nil {
		type agg struct {
			c     site.Check
			urls  []string
			lost  float64
			sites bool
		}
		m := map[string]*agg{}
		add := func(c site.Check, u string, whole bool) {
			if c.Status != site.Warn && c.Status != site.Fail {
				return
			}
			a := m[c.ID]
			if a == nil {
				a = &agg{c: c, sites: whole}
				m[c.ID] = a
			}
			if c.Status == site.Fail {
				a.c.Status = site.Fail
			}
			l := float64(c.Weight)
			if c.Status == site.Warn {
				l /= 2
			}
			a.lost += l
			if u != "" {
				a.urls = append(a.urls, u)
			}
		}
		for _, c := range au.Site {
			add(c, "", true)
		}
		for _, p := range au.Pages {
			for _, c := range p.Checks {
				if c.ID == "status" { // covered by the site-wide broken pages check
					continue
				}
				add(c, p.URL, false)
			}
		}
		for _, a := range m {
			act := Action{Area: "Website", Title: todo[a.c.ID], Fix: a.c.Fix, Basis: a.c.Basis, Where: a.urls}
			if a.sites {
				act.points, act.Why = a.lost, a.c.Detail
			} else {
				act.points = a.lost / float64(len(au.Pages))
				if a.c.Status == site.Fail && a.c.Category == "Access" && act.points < 4 {
					act.points = 4 // an unreachable page cannot be cited, however few there are
				}
				act.Why = fmt.Sprintf("Needs work on %d of %d pages checked.", len(a.urls), len(au.Pages))
			}
			if act.Where == nil {
				act.Where = []string{}
			}
			out = append(out, act)
		}
	}
	var lost []string
	rivals := map[string]int{}
	for _, p := range in.Prompts {
		if !p.Branded && p.Visible.N > 0 && len(p.Rivals) > 0 {
			lost = append(lost, p.Text)
			for _, r := range p.Rivals {
				rivals[r]++
			}
		}
	}
	if len(lost) > 0 {
		out = append(out, Action{Area: "Content", Title: "Answer the questions competitors win", Basis: "heuristic",
			Why:   fmt.Sprintf("On %d questions a competitor is named more often than you, most often %s.", len(lost), strings.Join(topKeys(rivals, 3), ", ")),
			Fix:   "Publish or improve one page per question. Test the draft in the content checker before it goes live.",
			Where: lost, points: 8})
	}
	var hosts []string
	for _, s := range in.Sources {
		if s.Owner == "" && s.Gap >= 2 && len(hosts) < 15 {
			hosts = append(hosts, s.Host)
		}
	}
	if len(hosts) > 0 {
		out = append(out, Action{Area: "Outreach", Title: "Get mentioned on sites AI tools already cite", Basis: "heuristic",
			Why:   "These sites were cited in answers that name a competitor and leave you out.",
			Fix:   "Look for honest ways in: correct a listing, offer an expert comment, share original data, ask to be included in a comparison.",
			Where: hosts, points: 7})
	}
	if in.Cited.N >= 10 && in.Cited.Pct < 10 {
		out = append(out, Action{Area: "Content", Title: "Your own site is rarely cited", Basis: "heuristic", Where: []string{},
			Why:    fmt.Sprintf("Your domain was cited in %d of %d answers that list sources.", in.Cited.Hits, in.Cited.N),
			Fix:    "Fix the Access items first, then publish pages that hold something others need to quote: original figures, definitions, prices, comparisons.",
			points: 6})
	}
	for i := range out {
		switch p := out[i].points; {
		case p >= 5:
			out[i].Priority = "high"
		case p >= 2:
			out[i].Priority = "medium"
		default:
			out[i].Priority = "low"
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].points != out[j].points {
			return out[i].points > out[j].points
		}
		return out[i].Title < out[j].Title
	})
	return out
}
