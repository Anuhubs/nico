// Package logs reads web server access logs and counts AI crawlers and
// visitors sent by AI tools. Visitor IP addresses are never kept.
package logs

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"geokeep/internal/site"
)

var combined = regexp.MustCompile(`\[(\d{2}/\w{3}/\d{4}):[^\]]*\] "(?:[A-Z]+) (\S+)[^"]*" (\d{3}) \S+(?: "((?:[^"\\]|\\.)*)" "((?:[^"\\]|\\.)*)")?`)

var referrers = []struct{ host, name string }{
	{"chatgpt.com", "ChatGPT"}, {"chat.openai.com", "ChatGPT"}, {"perplexity.ai", "Perplexity"}, {"gemini.google.com", "Gemini"},
	{"copilot.microsoft.com", "Copilot"}, {"claude.ai", "Claude"}, {"chat.mistral.ai", "Mistral"}, {"meta.ai", "Meta AI"}, {"grok.com", "Grok"}, {"chat.deepseek.com", "DeepSeek"},
}

type BotRow struct {
	site.Bot
	Hits   int    `json:"hits"`
	Errors int    `json:"errors"` // responses of 400 and above
	Last   string `json:"last"`
}
type Count struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}
type Day struct {
	Day       string `json:"day"`
	Bots      int    `json:"bots"`
	Referrals int    `json:"referrals"`
}
type Report struct {
	Lines     int      `json:"lines"`
	Unread    int      `json:"unread"`
	Bots      []BotRow `json:"bots"`
	Pages     []Count  `json:"pages"`
	Broken    []Count  `json:"broken"`
	Referrers []Count  `json:"referrers"`
	Landing   []Count  `json:"landing"`
	Days      []Day    `json:"days"`
}

type line struct {
	day, path, ref, ua string
	status             int
}

func parse(s string) (line, bool) {
	if strings.HasPrefix(s, "{") {
		return parseJSON(s)
	}
	m := combined.FindStringSubmatch(s)
	if m == nil {
		return line{}, false
	}
	t, err := time.Parse("02/Jan/2006", m[1])
	if err != nil {
		return line{}, false
	}
	st, _ := strconv.Atoi(m[3])
	return line{t.Format("2006-01-02"), m[2], m[4], m[5], st}, true
}

// parseJSON covers common JSON access logs (nginx, Caddy, Cloudflare exports).
func parseJSON(s string) (line, bool) {
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return line{}, false
	}
	if r, ok := m["request"].(map[string]any); ok { // Caddy
		if h, ok := r["headers"].(map[string]any); ok {
			for _, k := range []string{"User-Agent", "Referer"} {
				if v, ok := h[k].([]any); ok && len(v) > 0 {
					m[k] = v[0]
				}
			}
		}
		m["uri"] = r["uri"]
	}
	str := func(ks ...string) string {
		for _, k := range ks {
			switch v := m[k].(type) {
			case string:
				if v != "" {
					return v
				}
			case float64:
				return strconv.FormatFloat(v, 'f', -1, 64)
			}
		}
		return ""
	}
	l := line{path: str("uri", "request_uri", "path", "ClientRequestURI", "ClientRequestPath", "url"),
		ref: str("Referer", "http_referer", "referer", "referrer", "ClientRequestReferer"),
		ua:  str("User-Agent", "http_user_agent", "user_agent", "userAgent", "ClientRequestUserAgent")}
	l.status, _ = strconv.Atoi(str("status", "EdgeResponseStatus", "status_code"))
	ts := str("time", "timestamp", "ts", "time_iso8601", "time_local", "EdgeStartTimestamp", "@timestamp")
	if f, err := strconv.ParseFloat(ts, 64); err == nil {
		for f > 1e11 {
			f /= 1000
		}
		l.day = time.Unix(int64(f), 0).UTC().Format("2006-01-02")
	} else if len(ts) >= 10 {
		if t, err := time.Parse("2006-01-02", ts[:10]); err == nil {
			l.day = t.Format("2006-01-02")
		} else if len(ts) >= 11 {
			if t, err := time.Parse("02/Jan/2006", ts[:11]); err == nil {
				l.day = t.Format("2006-01-02")
			}
		}
	}
	return l, l.ua != "" && l.path != ""
}

// Analyse streams a log, plain or gzipped.
func Analyse(r io.Reader) (*Report, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	if b, _ := br.Peek(2); bytes.Equal(b, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		br = bufio.NewReaderSize(zr, 1<<16)
	}
	type ent struct {
		low string
		row *BotRow
	}
	var bots []ent
	for _, b := range site.Bots {
		if b.UA {
			bots = append(bots, ent{strings.ToLower(b.Token), &BotRow{Bot: b}})
		}
	}
	rep := &Report{}
	pages, broken, refs, landing := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	days := map[string]*Day{}
	day := func(k string) *Day {
		if days[k] == nil {
			days[k] = &Day{Day: k}
		}
		return days[k]
	}
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 1<<16), 4<<20)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		rep.Lines++
		l, ok := parse(s)
		if !ok {
			rep.Unread++
			continue
		}
		p, _, _ := strings.Cut(l.path, "?") // query strings can hold personal data
		ua := strings.ToLower(l.ua)
		isBot := false
		for _, b := range bots {
			if strings.Contains(ua, b.low) {
				isBot = true
				b.row.Hits++
				if l.day > b.row.Last {
					b.row.Last = l.day
				}
				pages[p]++
				if l.status >= 400 {
					b.row.Errors++
					broken[p]++
				}
				if l.day != "" {
					day(l.day).Bots++
				}
				break
			}
		}
		if isBot {
			continue
		}
		name := referrer(l.ref, l.path)
		if name != "" {
			refs[name]++
			landing[p]++
			if l.day != "" {
				day(l.day).Referrals++
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if rep.Lines == 0 {
		return nil, errors.New("the file is empty")
	}
	if rep.Unread == rep.Lines {
		return nil, errors.New("no line could be read. GeoKeep understands the Apache/nginx common and combined formats, and JSON lines")
	}
	rep.Bots = []BotRow{}
	for _, b := range bots {
		if b.row.Hits > 0 {
			rep.Bots = append(rep.Bots, *b.row)
		}
	}
	sort.SliceStable(rep.Bots, func(i, j int) bool { return rep.Bots[i].Hits > rep.Bots[j].Hits })
	rep.Pages, rep.Broken, rep.Referrers, rep.Landing = top(pages, 25), top(broken, 25), top(refs, 25), top(landing, 25)
	rep.Days = []Day{}
	for _, d := range days {
		rep.Days = append(rep.Days, *d)
	}
	sort.Slice(rep.Days, func(i, j int) bool { return rep.Days[i].Day < rep.Days[j].Day })
	return rep, nil
}

func referrer(ref, path string) string {
	if u, err := url.Parse(ref); err == nil && u.Hostname() != "" {
		h := strings.ToLower(u.Hostname())
		for _, r := range referrers {
			if h == r.host || strings.HasSuffix(h, "."+r.host) {
				return r.name
			}
		}
	}
	// ChatGPT adds utm_source=chatgpt.com to links it cites.
	if _, q, ok := strings.Cut(path, "?"); ok && strings.Contains(q, "utm_source=") {
		if v, err := url.ParseQuery(q); err == nil {
			for _, r := range referrers {
				if v.Get("utm_source") == r.host {
					return r.name
				}
			}
		}
	}
	return ""
}

func top(m map[string]int, n int) []Count {
	out := []Count{}
	for k, v := range m {
		out = append(out, Count{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
