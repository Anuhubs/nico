// Package insight turns raw AI answers into visibility numbers.
//
// Everything is computed from the saved answer text each time, so changing a
// brand's aliases or competitors re-grades the whole history.
package insight

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"nico/internal/store"
)

var mdURL = regexp.MustCompile(`\]\([^)]*\)`)
var bareURL = regexp.MustCompile(`https?://[^\s)\]>]+`)

type hit struct{ brand, start, end int }

func noSpaces(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai)
}
func wordRune(r rune) bool { return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !noSpaces(r) }

// find returns where each brand is named. An alias starting with "=" must match
// upper and lower case exactly, for brands that are also ordinary words.
func find(text string, brands []store.Brand) []hit {
	var hits []hit
	for i, b := range brands {
		for _, al := range append([]string{b.Name}, b.Aliases...) {
			pat := "(?i)"
			if strings.HasPrefix(al, "=") {
				pat, al = "", al[1:]
			}
			if al == "" {
				continue
			}
			re, err := regexp.Compile(pat + regexp.QuoteMeta(al))
			if err != nil {
				continue
			}
			first, _ := utf8.DecodeRuneInString(al)
			last, _ := utf8.DecodeLastRuneInString(al)
			for _, m := range re.FindAllStringIndex(text, -1) {
				before, _ := utf8.DecodeLastRuneInString(text[:m[0]])
				after, _ := utf8.DecodeRuneInString(text[m[1]:])
				if (m[0] > 0 && wordRune(first) && wordRune(before)) || (m[1] < len(text) && wordRune(last) && wordRune(after)) {
					continue
				}
				hits = append(hits, hit{i, m[0], m[1]})
			}
		}
	}
	// "Notion Calendar" must not also count as "Notion": keep the longest match.
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].start != hits[j].start {
			return hits[i].start < hits[j].start
		}
		return hits[i].end > hits[j].end
	})
	out := hits[:0]
	end := -1
	for _, h := range hits {
		if h.start >= end {
			out = append(out, h)
			end = h.end
		}
	}
	return out
}

// exact-case names: a brand name itself can be switched to exact matching by
// adding "=Name" as an alias.
func withExact(b store.Brand) store.Brand {
	for _, a := range b.Aliases {
		if a == "="+b.Name {
			c := b
			c.Name = a
			return c
		}
	}
	return b
}

// Host returns the site a citation points to. Gemini hands out redirect
// links and puts the real site in the title.
func Host(c store.Citation) string {
	h := store.CleanDomain(c.URL)
	if i := strings.IndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	if h == "vertexaisearch.cloud.google.com" {
		if t := store.CleanDomain(c.Title); strings.Contains(t, ".") && !strings.Contains(t, " ") {
			return t
		}
		return "unknown (Google redirect)"
	}
	return h
}

func owns(b store.Brand, host string) bool {
	for _, d := range b.Domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// Read is the analysis of one answer. Brand 0 is always the project's own brand.
type Read struct {
	store.Answer
	Branded   bool     `json:"branded"` // the question itself names the brand
	Mentioned bool     `json:"mentioned"`
	Rank      int      `json:"rank"` // order of first mention among tracked brands; 0 if absent
	Cited     bool     `json:"cited"`
	Tone      string   `json:"tone"`   // positive, neutral, negative or ""
	Brands    []string `json:"brands"` // tracked brands named, in order
	Hosts     []string `json:"hosts"`
	idx       []int
}

func analyse(p store.Project, a store.Answer) Read {
	brands := []store.Brand{withExact(p.Brand)}
	for _, c := range p.Competitors {
		brands = append(brands, withExact(c))
	}
	text := bareURL.ReplaceAllString(mdURL.ReplaceAllString(a.Text, "]"), " ")
	r := Read{Answer: a, Brands: []string{}, Hosts: []string{}}
	if r.Citations == nil {
		r.Citations = []store.Citation{}
	}
	r.Branded = len(find(a.Prompt, brands[:1])) > 0
	seen := map[int]bool{}
	for _, h := range find(text, brands) {
		if !seen[h.brand] {
			seen[h.brand] = true
			r.idx = append(r.idx, h.brand)
			r.Brands = append(r.Brands, strings.TrimPrefix(brands[h.brand].Name, "="))
			if h.brand == 0 {
				r.Mentioned, r.Rank = true, len(r.idx)
			}
		}
	}
	if r.Mentioned {
		r.Tone = tone(text, brands)
	}
	hs := map[string]bool{}
	for _, c := range a.Citations {
		h := Host(c)
		if h != "" && !hs[h] {
			hs[h] = true
			r.Hosts = append(r.Hosts, h)
			r.Cited = r.Cited || owns(p.Brand, h)
		}
	}
	return r
}

var posWords, negWords = set(`best excellent great leading top popular reliable trusted strong powerful easy intuitive affordable recommended recommend ideal robust fast favorite outstanding impressive love loved flexible comprehensive accurate secure winner standout seamless`),
	set(`bad poor worst weak expensive pricey slow limited lacks lacking difficult confusing complicated outdated unreliable complaints complaint buggy problem problems issue issues steep scam avoid disappointing clunky costly frustrating insecure lawsuit breach`)

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var sentences = regexp.MustCompile(`[^.!?\n]+[.!?\n]*`)

// tone is a rough English word count over the sentences that name the brand.
func tone(text string, brands []store.Brand) string {
	score := 0
	for _, s := range sentences.FindAllString(text, -1) {
		if len(find(s, brands[:1])) == 0 {
			continue
		}
		neg := false
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' }) {
			d := 0
			if posWords[w] {
				d = 1
			} else if negWords[w] {
				d = -1
			}
			if neg {
				d = -d
			}
			score += d
			neg = w == "not" || w == "no" || w == "never" || w == "without" || strings.HasSuffix(w, "n't") || (neg && d == 0 && len(w) < 5)
		}
	}
	switch {
	case score > 0:
		return "positive"
	case score < 0:
		return "negative"
	}
	return "neutral"
}

// Rate is a share with a 95% Wilson interval, so small samples look uncertain.
type Rate struct {
	Hits int     `json:"hits"`
	N    int     `json:"n"`
	Pct  float64 `json:"pct"`
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

func rate(h, n int) Rate {
	r := Rate{Hits: h, N: n}
	if n == 0 {
		return r
	}
	const z = 1.96
	p, f := float64(h)/float64(n), float64(n)
	mid := (p + z*z/(2*f)) / (1 + z*z/f)
	d := z / (1 + z*z/f) * math.Sqrt(p*(1-p)/f+z*z/(4*f*f))
	r.Pct = 100 * p
	r.Low, r.High = 100*math.Max(0, mid-d), 100*math.Min(1, mid+d)
	return r
}

// points grades one answer for one brand. Being named earns 50, coming first
// among tracked brands up to 30, and having your site cited 20. Parts that
// cannot be earned (no competitors tracked, no sources listed) are left out of
// the maximum instead of counting against the brand.
func points(rank int, cited, hasRivals, hasSources bool) (got, max float64) {
	max = 50
	if hasRivals {
		max += 30
	}
	if hasSources {
		max += 20
	}
	if rank > 0 {
		got = 50
		if hasRivals {
			got += []float64{30, 20, 10, 5}[min(rank, 4)-1]
		}
	}
	if cited {
		got += 20
	}
	return got, max
}

// score averages answer grades into one figure from 0 to 100.
type score struct {
	sum float64
	n   int
}

func (s *score) add(got, max float64) { s.sum += 100 * got / max; s.n++ }
func (s score) value() float64 {
	if s.n == 0 {
		return 0
	}
	return s.sum / float64(s.n)
}

type BrandStat struct {
	Name    string  `json:"name"`
	You     bool    `json:"you"`
	Score   float64 `json:"score"`
	Visible Rate    `json:"visible"`
	Share   float64 `json:"share"` // share of all tracked-brand mentions
	AvgRank float64 `json:"avgRank"`
	Cited   Rate    `json:"cited"`
}

type EngineStat struct {
	Engine  string  `json:"engine"`
	Score   float64 `json:"score"`
	Visible Rate    `json:"visible"`
	Cited   Rate    `json:"cited"`
}

// Cell is one prompt on one LLM.
type Cell struct {
	Score float64 `json:"score"`
	Hits  int     `json:"hits"`
	N     int     `json:"n"`
}

// Run is one prompt test.
type Run struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Answers int       `json:"answers"`
	Score   float64   `json:"score"`
}

type PromptStat struct {
	Score   float64         `json:"score"`
	ID      string          `json:"id"`
	Text    string          `json:"text"`
	Tag     string          `json:"tag"`
	Branded bool            `json:"branded"`
	Visible Rate            `json:"visible"`
	Cited   Rate            `json:"cited"`
	AvgRank float64         `json:"avgRank"`
	Engines map[string]Cell `json:"engines"`
	Rivals  []string        `json:"rivals"` // competitors named more often than you
}

type Source struct {
	Host    string   `json:"host"`
	Owner   string   `json:"owner"` // "you", a competitor's name, or ""
	Answers int      `json:"answers"`
	Share   float64  `json:"share"`
	Engines []string `json:"engines"`
	Gap     int      `json:"gap"` // answers that cite it, name a competitor and leave you out
	URLs    []string `json:"urls"`
}

type Point struct {
	Day     string             `json:"day"`
	Visible Rate               `json:"visible"`
	Brands  map[string]float64 `json:"brands"`
}

type Insight struct {
	Score   float64        `json:"score"`
	Runs    []Run          `json:"runs"`    // newest first, not filtered
	Answers int            `json:"answers"` // unbranded answers behind the numbers
	Branded int            `json:"branded"`
	Visible Rate           `json:"visible"`
	Cited   Rate           `json:"cited"` // among answers that cite anything
	Share   float64        `json:"share"`
	AvgRank float64        `json:"avgRank"`
	Tone    map[string]int `json:"tone"`
	Brands  []BrandStat    `json:"brands"`
	Engines []EngineStat   `json:"engines"`
	Prompts []PromptStat   `json:"prompts"`
	Sources []Source       `json:"sources"`
	Trend   []Point        `json:"trend"`
	Reads   []Read         `json:"-"`
}

type Filter struct {
	Since  time.Time
	Engine string
	Run    string
}

func avg(sum, n int) float64 {
	if n == 0 {
		return 0
	}
	return float64(sum) / float64(n)
}

// Build computes everything. Questions that already name the brand are kept out
// of the visibility figures, because naming it back proves nothing.
func Build(p store.Project, answers []store.Answer, f Filter) Insight {
	in := Insight{Tone: map[string]int{"positive": 0, "neutral": 0, "negative": 0}, Brands: []BrandStat{}, Engines: []EngineStat{}, Prompts: []PromptStat{}, Sources: []Source{}, Trend: []Point{}, Runs: []Run{}, Reads: []Read{}}
	names := []string{p.Brand.Name}
	for _, c := range p.Competitors {
		names = append(names, c.Name)
	}
	type tally struct {
		n, vis, cited, withCites, rankSum int
		score                             score
	}
	runs := map[string]*Run{}
	runScore := map[string]*score{}
	hasRivals := len(p.Competitors) > 0
	brand := make([]tally, len(names))
	eng, prom := map[string]*tally{}, map[string]*tally{}
	promEng := map[string]map[string]*tally{}
	promRival := map[string][]int{}
	at := func(m map[string]*tally, k string) *tally {
		if m[k] == nil {
			m[k] = &tally{}
		}
		return m[k]
	}
	type day struct {
		n     int
		brand []int
	}
	days := map[string]*day{}
	src := map[string]*Source{}
	srcEng, srcURL := map[string]map[string]bool{}, map[string]map[string]int{}
	mentions, withCites := 0, 0

	for _, a := range answers {
		r := analyse(p, a)
		got, max := points(r.Rank, r.Cited, hasRivals, len(r.Hosts) > 0)
		if a.Run != "" {
			if runs[a.Run] == nil {
				runs[a.Run], runScore[a.Run] = &Run{ID: a.Run, At: a.At}, &score{}
			}
			runs[a.Run].Answers++
			if !r.Branded {
				runScore[a.Run].add(got, max)
			}
		}
		if a.At.Before(f.Since) || (f.Engine != "" && a.Engine != f.Engine) || (f.Run != "" && a.Run != f.Run) {
			continue
		}
		in.Reads = append(in.Reads, r)
		if r.Tone != "" {
			in.Tone[r.Tone]++
		}
		rival := false
		for _, b := range r.idx {
			rival = rival || b > 0
		}
		for _, h := range r.Hosts {
			s := src[h]
			if s == nil {
				s = &Source{Host: h}
				if owns(p.Brand, h) {
					s.Owner = "you"
				} else {
					for _, c := range p.Competitors {
						if owns(c, h) {
							s.Owner = c.Name
						}
					}
				}
				src[h], srcEng[h], srcURL[h] = s, map[string]bool{}, map[string]int{}
			}
			s.Answers++
			srcEng[h][a.Engine] = true
			if rival && !r.Mentioned {
				s.Gap++
			}
			for _, c := range r.Citations {
				if Host(c) == h {
					srcURL[h][c.URL]++
				}
			}
		}
		// Per-prompt figures include branded prompts; headline figures do not.
		pt := at(prom, a.PromptID)
		if promEng[a.PromptID] == nil {
			promEng[a.PromptID] = map[string]*tally{}
			promRival[a.PromptID] = make([]int, len(names))
		}
		pe := at(promEng[a.PromptID], a.Engine)
		group := []*tally{pt, pe}
		if r.Branded {
			in.Branded++
		} else {
			in.Answers++
			group = append(group, at(eng, a.Engine))
		}
		for _, t := range group {
			t.n++
			t.score.add(got, max)
			if len(r.Hosts) > 0 {
				t.withCites++
			}
			if r.Cited {
				t.cited++
			}
			if r.Mentioned {
				t.vis++
				t.rankSum += r.Rank
			}
		}
		for _, b := range r.idx {
			promRival[a.PromptID][b]++
		}
		if r.Branded {
			continue
		}
		if len(r.Hosts) > 0 {
			withCites++
		}
		dk := a.At.Local().Format("2006-01-02")
		if days[dk] == nil {
			days[dk] = &day{brand: make([]int, len(names))}
		}
		days[dk].n++
		for pos, b := range r.idx {
			brand[b].vis++
			brand[b].rankSum += pos + 1
			mentions++
			days[dk].brand[b]++
		}
		rank := make([]int, len(names))
		for pos, b := range r.idx {
			rank[b] = pos + 1
		}
		for b := range names {
			cited := false
			own := p.Brand
			if b > 0 {
				own = p.Competitors[b-1]
			}
			for _, h := range r.Hosts {
				if owns(own, h) {
					brand[b].cited++
					cited = true
					break
				}
			}
			brand[b].score.add(points(rank[b], cited, hasRivals, len(r.Hosts) > 0))
		}
	}

	for i, n := range names {
		b := BrandStat{Name: n, You: i == 0, Score: brand[i].score.value(), Visible: rate(brand[i].vis, in.Answers), Cited: rate(brand[i].cited, withCites), AvgRank: avg(brand[i].rankSum, brand[i].vis)}
		if mentions > 0 {
			b.Share = 100 * float64(brand[i].vis) / float64(mentions)
		}
		in.Brands = append(in.Brands, b)
	}
	you := in.Brands[0]
	in.Score = you.Score
	in.Visible, in.Cited, in.Share, in.AvgRank = you.Visible, you.Cited, you.Share, you.AvgRank
	sort.SliceStable(in.Brands, func(i, j int) bool { return in.Brands[i].Score > in.Brands[j].Score })
	for id, r := range runs {
		r.Score = runScore[id].value()
		in.Runs = append(in.Runs, *r)
	}
	sort.Slice(in.Runs, func(i, j int) bool { return in.Runs[i].At.After(in.Runs[j].At) })
	for k, t := range eng {
		in.Engines = append(in.Engines, EngineStat{k, t.score.value(), rate(t.vis, t.n), rate(t.cited, t.withCites)})
	}
	sort.Slice(in.Engines, func(i, j int) bool { return in.Engines[i].Engine < in.Engines[j].Engine })

	own := []store.Brand{withExact(p.Brand)}
	for _, q := range p.Prompts {
		ps := PromptStat{ID: q.ID, Text: q.Text, Tag: q.Tag, Branded: len(find(q.Text, own)) > 0, Engines: map[string]Cell{}, Rivals: []string{}}
		if t := prom[q.ID]; t != nil {
			ps.Score = t.score.value()
			ps.Visible, ps.Cited, ps.AvgRank = rate(t.vis, t.n), rate(t.cited, t.withCites), avg(t.rankSum, t.vis)
			for e, x := range promEng[q.ID] {
				ps.Engines[e] = Cell{x.score.value(), x.vis, x.n}
			}
			for b := 1; b < len(names); b++ {
				if promRival[q.ID][b] > t.vis {
					ps.Rivals = append(ps.Rivals, names[b])
				}
			}
		}
		in.Prompts = append(in.Prompts, ps)
	}
	total := len(in.Reads)
	for h, s := range src {
		for e := range srcEng[h] {
			s.Engines = append(s.Engines, e)
		}
		sort.Strings(s.Engines)
		s.URLs = topKeys(srcURL[h], 10)
		s.Share = 100 * float64(s.Answers) / float64(total)
		in.Sources = append(in.Sources, *s)
	}
	sort.Slice(in.Sources, func(i, j int) bool {
		if in.Sources[i].Answers != in.Sources[j].Answers {
			return in.Sources[i].Answers > in.Sources[j].Answers
		}
		return in.Sources[i].Host < in.Sources[j].Host
	})
	for k, d := range days {
		pt := Point{Day: k, Visible: rate(d.brand[0], d.n), Brands: map[string]float64{}}
		for i, n := range names {
			pt.Brands[n] = 100 * float64(d.brand[i]) / float64(d.n)
		}
		in.Trend = append(in.Trend, pt)
	}
	sort.Slice(in.Trend, func(i, j int) bool { return in.Trend[i].Day < in.Trend[j].Day })
	sort.SliceStable(in.Reads, func(i, j int) bool { return in.Reads[i].At.After(in.Reads[j].At) })
	return in
}

func topKeys(m map[string]int, n int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if m[out[i]] != m[out[j]] {
			return m[out[i]] > m[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
