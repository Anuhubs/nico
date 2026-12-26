package site

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Status string

const (
	Pass Status = "pass"
	Warn Status = "warn"
	Fail Status = "fail"
	NA   Status = "na"
)

// Check is one graded test. Basis says how strong the reason behind it is:
//
//	documented - search or AI companies say so in their own documentation
//	research   - supported by the GEO paper (Aggarwal et al., KDD 2024, arXiv:2311.09735)
//	heuristic  - sensible practice, no published proof of its effect
type Check struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Basis    string `json:"basis"`
	Weight   int    `json:"weight"`
	Status   Status `json:"status"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix,omitempty"`
	Todo     string `json:"todo,omitempty"` // the fix as a short heading
}

type def struct {
	cat, title, basis string
	weight            int
	fix, todo         string
}

const (
	catAccess    = "Access"
	catStructure = "Structure"
	catEvidence  = "Evidence"
	catIdentity  = "Identity"
)

var defs = map[string]def{
	"status":       {catAccess, "Page loads", "documented", 10, "Fix the error or redirect the address to a working page.", ""},
	"robots":       {catAccess, "AI search crawlers are allowed", "documented", 10, "Remove the robots.txt rule that blocks these crawlers. The robots.txt builder can write a version that allows search but blocks training.", "Let AI search crawlers in"},
	"index":        {catAccess, "Page may be indexed and quoted", "documented", 9, "Remove noindex, nosnippet or max-snippet:0 from the robots meta tag or X-Robots-Tag header.", "Allow pages to be indexed and quoted"},
	"rendered":     {catAccess, "Text is present without JavaScript", "documented", 9, "Render the main text on the server. Many AI crawlers do not run JavaScript and see an empty page.", "Show page text without JavaScript"},
	"https":        {catAccess, "Served over HTTPS", "documented", 3, "Serve the page over HTTPS.", "Serve every page over HTTPS"},
	"title":        {catStructure, "Clear title", "documented", 5, "Give the page its own title of roughly 15 to 70 characters that says what it answers.", "Write clearer page titles"},
	"desc":         {catStructure, "Meta description", "documented", 2, "Write a one or two sentence summary in the description tag.", "Write meta descriptions"},
	"h1":           {catStructure, "One main heading", "heuristic", 3, "Use exactly one H1 that states the topic.", "Use one main heading per page"},
	"headings":     {catStructure, "Subheadings divide the page", "heuristic", 5, "Add a subheading about every 300 words so each section can be lifted out on its own.", "Break pages up with subheadings"},
	"questions":    {catStructure, "Headings match real questions", "heuristic", 4, "Turn some subheadings into the questions people ask, such as \"How much does X cost?\".", "Use real questions as subheadings"},
	"answerfirst":  {catStructure, "Sections open with a direct answer", "heuristic", 7, "Start each section with a plain answer of 15 to 80 words, then explain.", "Open each section with a direct answer"},
	"scannable":    {catStructure, "Lists or tables", "heuristic", 3, "Put steps in a list and comparisons in a table.", "Add lists or tables"},
	"paragraphs":   {catStructure, "Short paragraphs", "heuristic", 3, "Split paragraphs longer than about 100 words.", "Shorten long paragraphs"},
	"stats":        {catEvidence, "Specific numbers", "research", 6, "Replace vague claims with real figures: percentages, prices, sizes, dates. Only use numbers you can back up.", "Add specific numbers"},
	"sources":      {catEvidence, "Links to outside sources", "research", 6, "Cite and link the original source for facts you did not produce yourself.", "Link to your sources"},
	"quotes":       {catEvidence, "Quotations", "research", 4, "Quote a named expert, customer or study.", "Add quotations"},
	"fresh":        {catEvidence, "Visible, recent date", "heuristic", 4, "Show a published or updated date and mark it up. Only change it when the content really changes.", "Show and maintain page dates"},
	"author":       {catEvidence, "Named author", "heuristic", 3, "Name the author and link to a short biography.", "Name the author"},
	"depth":        {catEvidence, "Enough substance", "heuristic", 4, "Pages under about 150 words rarely contain a quotable answer. Expand the page or merge it with another.", "Expand or merge thin pages"},
	"schema":       {catIdentity, "Structured data", "documented", 5, "Add JSON-LD that describes the page. The schema builder can write it.", "Add structured data"},
	"canonical":    {catIdentity, "Canonical address", "documented", 3, "Add a canonical link so the same content is not split over several addresses.", "Add canonical addresses"},
	"lang":         {catIdentity, "Language declared", "documented", 1, "Set the lang attribute on the html tag.", "Declare the page language"},
	"alt":          {catIdentity, "Images described", "documented", 2, "Add alt text to images that carry meaning, and alt=\"\" to decorative ones.", "Describe your images"},
	"coverage":     {catStructure, "Covers the target question", "heuristic", 9, "Answer the question in its own words near the top, ideally right under a heading that repeats it.", ""},
	"readable":     {catStructure, "Easy to read", "research", 4, "Shorten sentences and use everyday words.", ""},
	"site_sitemap": {catAccess, "Sitemap", "documented", 5, "Publish a sitemap.xml and name it in robots.txt.", "Publish a sitemap"},
	"site_org":     {catIdentity, "Organization markup", "documented", 6, "Add Organization JSON-LD to the homepage, with sameAs links to your official profiles.", "Complete your Organization markup"},
	"site_about":   {catIdentity, "About and contact pages", "heuristic", 3, "Link an about page and a contact page from the homepage so the company can be verified.", "Add about and contact pages"},
	"site_titles":  {catStructure, "Titles are unique", "documented", 4, "Give each page its own title.", "Give each page its own title"},
	"site_broken":  {catAccess, "No broken pages found", "documented", 5, "Fix or redirect the broken addresses, then update links to them.", "Fix broken pages"},
	"site_botwall": {catAccess, "Firewall lets AI crawlers in", "heuristic", 8, "Check the bot settings of your CDN or firewall. Allow verified AI search crawlers.", "Check that your firewall lets AI crawlers in"},
	"site_llms":    {catIdentity, "llms.txt", "heuristic", 0, "Optional. No major AI company has confirmed that it uses llms.txt. The builder can write one if you want it.", ""},
}

func mk(id string, s Status, detail string) Check {
	d := defs[id]
	c := Check{ID: id, Category: d.cat, Title: d.title, Basis: d.basis, Weight: d.weight, Status: s, Detail: detail}
	if s == Warn || s == Fail {
		c.Fix, c.Todo = d.fix, d.todo
	}
	return c
}

func grade(ok, almost bool) Status {
	if ok {
		return Pass
	}
	if almost {
		return Warn
	}
	return Fail
}

// Score is the weighted share of checks passed, 0 to 100. Warnings count half.
func Score(cs []Check) int {
	var got, max float64
	for _, c := range cs {
		if c.Status == NA {
			continue
		}
		w := float64(c.Weight)
		max += w
		switch c.Status {
		case Pass:
			got += w
		case Warn:
			got += w / 2
		}
	}
	if max == 0 {
		return 0
	}
	return int(math.Round(100 * got / max))
}

var (
	statRE  = regexp.MustCompile(`(?i)[$€£₹¥]\s?\d|\d[\d.,]*\s?(?:%|percent\b|per cent\b|x\b|million\b|billion\b|thousand\b|lakh\b|crore\b|hours?\b|days?\b|weeks?\b|minutes?\b|seconds?\b|months?\b|years?\b|users?\b|customers?\b|people\b|kg\b|km\b|mb\b|gb\b|ms\b)|\b\d{1,3}(?:,\d{3})+\b`)
	qStart  = regexp.MustCompile(`(?i)^(?:how|what|why|when|where|who|which|can|do|does|is|are|should|will)\b`)
	quoteRE = regexp.MustCompile(`["“][^"”]{40,400}["”]`)
	snipRE  = regexp.MustCompile(`max-snippet:\s*0\b`)
)

func isQuestion(s string) bool {
	return strings.ContainsAny(s, "?？") || qStart.MatchString(s)
}

// contentChecks grade the words themselves. They work on a live page or a pasted draft.
func contentChecks(d *Doc) []Check {
	words := d.WordCount()
	short := words < 300
	var out []Check
	add := func(id string, s Status, f string, a ...any) { out = append(out, mk(id, s, fmt.Sprintf(f, a...))) }

	h1, subs, qs, answered := 0, 0, 0, 0
	long, paras := 0, 0
	for i, b := range d.Blocks {
		switch b.Kind {
		case "h1":
			h1++
		case "h2", "h3":
			subs++
			if isQuestion(b.Text) {
				qs++
			}
			if i+1 < len(d.Blocks) && d.Blocks[i+1].Kind == "p" {
				if n := Words(d.Blocks[i+1].Text); n >= 15 && n <= 80 {
					answered++
				}
			}
		case "p":
			if n := Words(b.Text); n >= 10 {
				paras++
				if n > 100 {
					long++
				}
			}
		}
	}
	add("h1", grade(h1 == 1, h1 > 1), "%d H1 headings", h1)
	add("depth", grade(words >= 300, words >= 150), "%d words in the main content", words)
	if short {
		for _, id := range []string{"headings", "questions", "answerfirst", "scannable", "stats", "sources", "quotes"} {
			add(id, NA, "Not graded: under 300 words")
		}
	} else {
		want := words / 300
		if want < 2 {
			want = 2
		}
		add("headings", grade(subs >= want, subs > 0), "%d subheadings for %d words", subs, words)
		if subs == 0 {
			add("questions", Fail, "No subheadings")
			add("answerfirst", Fail, "No subheadings to answer under")
		} else {
			add("questions", grade(qs*4 >= subs, qs > 0 || subs < 3), "%d of %d subheadings are questions", qs, subs)
			add("answerfirst", grade(answered*2 >= subs, answered*4 >= subs), "%d of %d sections open with a paragraph of 15 to 80 words", answered, subs)
		}
		add("scannable", grade(d.Lists+d.Tables > 0, true), "%d lists, %d tables", d.Lists, d.Tables)
		text := d.Text()
		stats := len(statRE.FindAllString(text, -1))
		add("stats", grade(stats*250 >= words, stats > 0), "%d specific figures in %d words", stats, words)
		ext := d.external()
		add("sources", grade(ext >= 2, ext == 1), "%d outside websites linked from the main content", ext)
		q := d.Quotes + len(quoteRE.FindAllString(text, -1))
		add("quotes", grade(q > 0, true), "%d quotations", q)
	}
	if paras > 0 {
		add("paragraphs", grade(long*10 <= paras, long*4 <= paras), "%d of %d paragraphs are over 100 words", long, paras)
	}
	return out
}

func (d *Doc) external() int {
	own := ""
	if d.Canonical != "" {
		own = hostOf(d.Canonical)
	}
	seen := map[string]bool{}
	for _, l := range d.MainLinks {
		h := hostOf(l.URL)
		if h != "" && h != own && !strings.HasSuffix(h, "."+own) && !social[h] {
			seen[h] = true
		}
	}
	return len(seen)
}

var social = map[string]bool{"facebook.com": true, "twitter.com": true, "x.com": true, "linkedin.com": true, "instagram.com": true,
	"youtube.com": true, "pinterest.com": true, "tiktok.com": true, "wa.me": true, "t.me": true, "reddit.com": true}

var dateLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02", "2006-01-02T15:04:05-0700", "January 2, 2006", "2006/01/02"}

func parseDate(s string) (time.Time, bool) {
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, strings.TrimSpace(s)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

var articleTypes = map[string]bool{"Article": true, "BlogPosting": true, "NewsArticle": true, "TechArticle": true, "Report": true, "HowTo": true, "Review": true}

// pageChecks grade a fetched page. d is nil when the page did not load as HTML.
func pageChecks(p *Page, d *Doc, rb Robots, now time.Time) []Check {
	var out []Check
	add := func(id string, s Status, f string, a ...any) { out = append(out, mk(id, s, fmt.Sprintf(f, a...))) }
	if p.Status != 200 || d == nil {
		add("status", Fail, "HTTP status %d", p.Status)
		return out
	}
	add("status", Pass, "HTTP status 200")

	var blocked []string
	for _, b := range Bots {
		if b.Purpose == "search" && !rb.Allowed(b.Token, p.path) {
			blocked = append(blocked, b.Token)
		}
	}
	if len(blocked) == 0 {
		add("robots", Pass, "No AI search crawler is blocked")
	} else {
		add("robots", grade(false, len(blocked) <= 2), "Blocked: %s", strings.Join(blocked, ", "))
	}
	dir := d.Robots + "," + strings.ToLower(p.xRobots)
	switch {
	case strings.Contains(dir, "noindex") || strings.Contains(dir, "none"):
		add("index", Fail, "Marked noindex")
	case strings.Contains(dir, "nosnippet") || snipRE.MatchString(dir):
		add("index", Fail, "Snippets are forbidden, so the page cannot be quoted")
	default:
		add("index", Pass, "No restriction found")
	}
	if d.AllWords < 50 && d.Scripts >= 2 {
		add("rendered", Fail, "Only %d words without JavaScript, and %d scripts", d.AllWords, d.Scripts)
	} else {
		add("rendered", Pass, "%d words without JavaScript", d.AllWords)
	}
	add("https", grade(strings.HasPrefix(p.URL, "https://"), false), "%s", strings.SplitN(p.URL, ":", 2)[0])
	n := len([]rune(d.Title))
	add("title", grade(n >= 15 && n <= 70, n > 0), "%d characters", n)
	n = len([]rune(d.Description))
	add("desc", grade(n >= 50 && n <= 200, n > 0), "%d characters", n)

	out = append(out, contentChecks(d)...)

	article := false
	for _, t := range d.SchemaTypes {
		article = article || articleTypes[t]
	}
	article = article || d.Published != "" || strings.Contains(p.path, "/blog/") || strings.Contains(p.path, "/news/")
	if article {
		date := d.Modified
		if date == "" {
			date = d.Published
		}
		if t, ok := parseDate(date); ok {
			days := int(now.Sub(t).Hours() / 24)
			add("fresh", grade(days <= 365, true), "Last dated %s", t.Format("2 Jan 2006"))
		} else if date != "" {
			add("fresh", Warn, "Date %q is not in a standard format", date)
		} else {
			add("fresh", Fail, "No machine-readable date")
		}
		add("author", grade(d.Author != "", false), "%s", orNone(d.Author))
	} else {
		add("fresh", NA, "Not graded: not an article")
		add("author", NA, "Not graded: not an article")
	}
	switch {
	case d.SchemaErrors > 0:
		add("schema", Fail, "%d JSON-LD blocks cannot be parsed", d.SchemaErrors)
	case len(d.SchemaTypes) > 0:
		add("schema", Pass, "%s", strings.Join(d.SchemaTypes, ", "))
	default:
		add("schema", Fail, "None found")
	}
	add("canonical", grade(d.Canonical != "", true), "%s", orNone(d.Canonical))
	add("lang", grade(d.Lang != "", true), "%s", orNone(d.Lang))
	if d.Images > 0 {
		add("alt", grade(d.ImagesNoAlt == 0, d.ImagesNoAlt*4 <= d.Images), "%d of %d images have no alt attribute", d.ImagesNoAlt, d.Images)
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "None found"
	}
	return s
}

// Passage is the part of a page that best answers a question.
type Passage struct {
	Heading string `json:"heading"`
	Text    string `json:"text"`
	Match   int    `json:"match"` // share of the question's key words found, 0-100
}

// Review grades content on its own, optionally against a target question.
type Review struct {
	Score    int       `json:"score"`
	Words    int       `json:"words"`
	Checks   []Check   `json:"checks"`
	Best     []Passage `json:"best"`
	Missing  []string  `json:"missing"`
	Reading  float64   `json:"reading"`
	Title    string    `json:"title"`
	Question string    `json:"question"`
}

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an the and or but of for to in on at by with from is are was were be been do does did can could should would will how what why when where who which that this these those it its my your our their i you we they me us as if than then so not no vs best good") {
		stop[w] = true
	}
}

func stem(w string) string {
	for _, s := range []string{"ing", "ies", "ed", "es", "s", "e"} {
		if len(w) > len(s)+3 && strings.HasSuffix(w, s) {
			w = strings.TrimSuffix(w, s)
			if s == "ies" {
				w += "y"
			}
			return strings.TrimSuffix(w, "e")
		}
	}
	return w
}

func terms(s string) map[string]string {
	out := map[string]string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !stop[w] {
			out[stem(w)] = w
		}
	}
	return out
}

func passages(d *Doc) []Passage {
	var out []Passage
	h := ""
	for _, b := range d.Blocks {
		if b.Kind[0] == 'h' && len(b.Kind) == 2 {
			h = b.Text
			continue
		}
		// Join short neighbours under the same heading into one passage.
		if n := len(out); n > 0 && out[n-1].Heading == h && Words(out[n-1].Text)+Words(b.Text) <= 90 {
			out[n-1].Text += " " + b.Text
		} else {
			out = append(out, Passage{Heading: h, Text: b.Text})
		}
	}
	return out
}

func ReviewDoc(d *Doc, question string) Review {
	r := Review{Words: d.WordCount(), Title: d.Title, Question: question, Best: []Passage{}, Missing: []string{}}
	r.Checks = contentChecks(d)
	if q := terms(question); len(q) > 0 {
		all := terms(d.Text())
		for k, w := range q {
			if _, ok := all[k]; !ok {
				r.Missing = append(r.Missing, w)
			}
		}
		sort.Strings(r.Missing)
		ps := passages(d)
		for i := range ps {
			have := terms(ps[i].Heading + " " + ps[i].Text)
			n := 0
			for k := range q {
				if _, ok := have[k]; ok {
					n++
				}
			}
			ps[i].Match = 100 * n / len(q)
		}
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].Match > ps[j].Match })
		for _, p := range ps {
			if len(r.Best) < 3 && p.Match > 0 {
				r.Best = append(r.Best, p)
			}
		}
		top := 0
		if len(r.Best) > 0 {
			top = r.Best[0].Match
		}
		r.Checks = append([]Check{mk("coverage", grade(top >= 80, top >= 50), fmt.Sprintf("The best passage contains %d%% of the question's key words", top))}, r.Checks...)
	}
	if fre, ok := flesch(d); ok {
		r.Reading = fre
		r.Checks = append(r.Checks, mk("readable", grade(fre >= 50, fre >= 30), fmt.Sprintf("Flesch reading ease %.0f (higher is easier; 60 is plain English)", fre)))
	}
	r.Score = Score(r.Checks)
	return r
}

var sentRE = regexp.MustCompile(`[.!?]+(?:\s|$)`)

// flesch is only meaningful for English, so other scripts and short texts are skipped.
func flesch(d *Doc) (float64, bool) {
	var words, syl, sents, common int
	for _, b := range d.Blocks {
		if b.Kind != "p" && b.Kind != "li" && b.Kind != "quote" {
			continue
		}
		n := len(sentRE.FindAllString(b.Text, -1))
		if n == 0 {
			n = 1
		}
		sents += n
		for _, w := range strings.Fields(strings.ToLower(b.Text)) {
			w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) })
			if w == "" {
				continue
			}
			words++
			syl += syllables(w)
			switch w {
			case "the", "and", "of", "to", "is", "in", "that", "for", "you", "with":
				common++
			}
		}
	}
	if words < 100 || common*20 < words {
		return 0, false
	}
	return 206.835 - 1.015*float64(words)/float64(sents) - 84.6*float64(syl)/float64(words), true
}

func syllables(w string) int {
	n, prev := 0, false
	for _, r := range w {
		v := strings.ContainsRune("aeiouy", r)
		if v && !prev {
			n++
		}
		prev = v
	}
	if strings.HasSuffix(w, "e") && !strings.HasSuffix(w, "le") && n > 1 {
		n--
	}
	if n == 0 {
		n = 1
	}
	return n
}
