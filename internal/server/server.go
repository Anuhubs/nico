// Package server is the local web app.
package server

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"nico/internal/engines"
	"nico/internal/insight"
	"nico/internal/logs"
	"nico/internal/netx"
	"nico/internal/site"
	"nico/internal/store"
)

//go:embed web
var webFS embed.FS

type Config struct {
	Version      string
	Password     string // set when shared on a network
	AllowPrivate bool
}

type Server struct {
	cfg    Config
	st     *store.Store
	ledger *netx.Ledger
	runner *engines.Runner
	jobs   *jobs
}

func New(ctx context.Context, cfg Config, st *store.Store, l *netx.Ledger) *Server {
	s := &Server{cfg: cfg, st: st, ledger: l, runner: engines.New(l), jobs: &jobs{m: map[string]*Job{}}}
	go s.schedule(ctx)
	return s
}

type badRequest struct{ error }

type apiFunc func(w http.ResponseWriter, r *http.Request) (any, error)

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(pat string, f apiFunc) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			v, err := f(w, r)
			if err != nil {
				code := 500
				var br badRequest
				switch {
				case errors.Is(err, store.ErrNotFound):
					code = 404
				case errors.Is(err, errBusy):
					code = 409
				case errors.As(err, &br):
					code = 400
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			if v != nil {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(v)
			}
		})
	}
	ok := map[string]bool{"ok": true}

	api("GET /api/state", s.state)
	api("PUT /api/engines/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Model, BaseURL string
			Key            *string
		}
		if err := read(r, &b); err != nil {
			return nil, err
		}
		if err := s.st.UpdateEngine(r.PathValue("id"), b.Model, b.BaseURL, b.Key); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			return nil, badRequest{err}
		}
		return s.state(w, r)
	})
	api("POST /api/engines/{id}/models", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		es, err := s.st.Engines()
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if e.ID == r.PathValue("id") {
				ids, err := s.runner.Models(r.Context(), e)
				if err != nil {
					return nil, badRequest{err}
				}
				return map[string]any{"models": ids}, nil
			}
		}
		return nil, store.ErrNotFound
	})
	api("GET /api/network", func(http.ResponseWriter, *http.Request) (any, error) { return s.ledger.Recent(), nil })
	api("DELETE /api/network", func(http.ResponseWriter, *http.Request) (any, error) { return ok, s.ledger.Clear() })
	api("GET /api/jobs/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if j, found := s.jobs.get(r.PathValue("id")); found {
			return j, nil
		}
		return nil, store.ErrNotFound
	})
	api("DELETE /api/jobs/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		s.jobs.stop(r.PathValue("id"))
		return ok, nil
	})

	api("POST /api/projects", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var p store.Project
		if err := read(r, &p); err != nil {
			return nil, err
		}
		p.ID, p.Created, p.LastRun, p.Demo = store.NewID(), time.Now(), time.Time{}, false
		if err := p.Clean(); err != nil {
			return nil, badRequest{err}
		}
		return p, s.st.SaveProject(p)
	})
	api("POST /api/demo", func(http.ResponseWriter, *http.Request) (any, error) { return Demo(s.st) })
	api("POST /api/import", s.importProject)
	api("PUT /api/projects/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var b store.Project
		if err := read(r, &b); err != nil {
			return nil, err
		}
		return s.st.UpdateProject(r.PathValue("id"), func(p *store.Project) error {
			b.ID, b.Created, b.LastRun, b.Demo = p.ID, p.Created, p.LastRun, p.Demo
			if err := b.Clean(); err != nil {
				return badRequest{err}
			}
			*p = b
			return nil
		})
	})
	api("DELETE /api/projects/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		for _, j := range s.jobs.running(r.PathValue("id")) {
			s.jobs.stop(j.ID)
		}
		return ok, s.st.DeleteProject(r.PathValue("id"))
	})
	api("GET /api/projects/{id}/insight", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		p, in, au, hist, err := s.load(r)
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": p, "insight": in, "plan": insight.Plan(in, au), "audit": au, "audits": hist, "jobs": s.jobs.running(p.ID)}, nil
	})
	api("GET /api/projects/{id}/answers", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		_, in, _, _, err := s.load(r)
		if err != nil {
			return nil, err
		}
		q := r.URL.Query()
		out := []insight.Read{}
		total := 0
		for _, a := range in.Reads {
			if (q.Get("prompt") != "" && a.PromptID != q.Get("prompt")) || (q.Get("host") != "" && !slices.Contains(a.Hosts, q.Get("host"))) ||
				(q.Get("show") == "missing" && a.Mentioned) || (q.Get("show") == "named" && !a.Mentioned) {
				continue
			}
			total++
			if len(out) < 200 {
				out = append(out, a)
			}
		}
		return map[string]any{"answers": out, "total": total}, nil
	})
	api("POST /api/projects/{id}/answers", s.addManual)
	api("DELETE /api/projects/{id}/answers/{aid}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return ok, s.st.DeleteAnswer(r.PathValue("id"), r.PathValue("aid"))
	})
	api("POST /api/projects/{id}/run", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var o RunOptions
		if err := read(r, &o); err != nil {
			return nil, err
		}
		p, err := s.st.Project(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return s.startRun(p, o)
	})
	api("POST /api/projects/{id}/audit", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var o struct {
			URL      string
			MaxPages int
			Probe    bool
		}
		if err := read(r, &o); err != nil {
			return nil, err
		}
		p, err := s.st.Project(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if _, err := site.NormalizeURL(o.URL); err != nil {
			return nil, badRequest{err}
		}
		return s.startAudit(p, site.Options{URL: o.URL, MaxPages: o.MaxPages, ProbeUA: o.Probe})
	})
	api("POST /api/check", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ URL, Text, Question string }
		if err := read(r, &b); err != nil {
			return nil, err
		}
		if strings.TrimSpace(b.Text) != "" {
			return site.ReviewDoc(site.ParseText(b.Text), b.Question), nil
		}
		d, err := site.FetchDoc(r.Context(), netx.Client(s.ledger, "Content checker", 30*time.Second, !s.cfg.AllowPrivate), b.URL)
		if err != nil {
			return nil, badRequest{err}
		}
		return site.ReviewDoc(d, b.Question), nil
	})
	api("POST /api/logs", func(w http.ResponseWriter, r *http.Request) (any, error) {
		rep, err := logs.Analyse(http.MaxBytesReader(w, r.Body, 4<<30))
		if err != nil {
			return nil, badRequest{err}
		}
		return rep, nil
	})
	api("GET /api/projects/{id}/export/{file}", s.export)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":"not found"}`, 404) })

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServerFS(sub))
	return s.guard(mux)
}

// guard protects a server that has no login from other websites open in the
// same browser: the Host check stops DNS rebinding, and the custom header stops
// cross-site form posts.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if s.cfg.Password != "" {
			_, pw, _ := r.BasicAuth()
			if subtle.ConstantTimeCompare([]byte(pw), []byte(s.cfg.Password)) != 1 {
				h.Set("WWW-Authenticate", `Basic realm="Nico", charset="UTF-8"`)
				http.Error(w, "Password required. Any user name works.", http.StatusUnauthorized)
				return
			}
		} else {
			host := r.Host
			if x, _, err := net.SplitHostPort(host); err == nil {
				host = x
			}
			host = strings.Trim(host, "[]")
			if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				http.Error(w, "Nico only answers on this computer. Open http://127.0.0.1 with the port shown at start.", http.StatusForbidden)
				return
			}
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-Nico") != "1" {
			http.Error(w, "missing X-Nico header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func read(r *http.Request, v any) error {
	b, err := netx.ReadAll(r.Body, 8<<20)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return badRequest{fmt.Errorf("could not read the request: %w", err)}
	}
	return nil
}

func (s *Server) state(http.ResponseWriter, *http.Request) (any, error) {
	es, err := s.st.Engines()
	if err != nil {
		return nil, err
	}
	type eng struct {
		store.Engine
		Key    string `json:"key,omitempty"` // always blank: keys are never sent back
		HasKey bool   `json:"hasKey"`
		Ready  bool   `json:"ready"`
	}
	out := []eng{}
	for _, e := range es {
		x := eng{HasKey: e.Key != "", Ready: engines.Ready(e) == nil}
		e.Key = ""
		x.Engine = e
		out = append(out, x)
	}
	ps, err := s.st.Projects()
	if err != nil {
		return nil, err
	}
	return map[string]any{"version": s.cfg.Version, "dataDir": s.st.Dir, "shared": s.cfg.Password != "", "engines": out, "projects": ps, "bots": site.Bots}, nil
}

type auditPoint struct {
	At    time.Time `json:"at"`
	Score int       `json:"score"`
	URL   string    `json:"url"`
}

func (s *Server) load(r *http.Request) (p store.Project, in insight.Insight, au *site.Audit, hist []auditPoint, err error) {
	id := r.PathValue("id")
	if p, err = s.st.Project(id); err != nil {
		return
	}
	as, err := s.st.Answers(id)
	if err != nil {
		return
	}
	f := insight.Filter{Engine: r.URL.Query().Get("engine"), Run: r.URL.Query().Get("run")}
	if d, _ := strconv.Atoi(r.URL.Query().Get("days")); d > 0 {
		f.Since = time.Now().AddDate(0, 0, -d)
	}
	in = insight.Build(p, as, f)
	raw, err := s.st.Audits(id)
	if err != nil {
		return
	}
	hist = []auditPoint{}
	for i, b := range raw {
		var a site.Audit
		if json.Unmarshal(b, &a) != nil {
			continue
		}
		hist = append(hist, auditPoint{a.At, a.Score, a.URL})
		if i == len(raw)-1 {
			au = &a
		}
	}
	return
}

func (s *Server) addManual(_ http.ResponseWriter, r *http.Request) (any, error) {
	var b struct{ PromptID, Engine, Text, Sources string }
	if err := read(r, &b); err != nil {
		return nil, err
	}
	p, err := s.st.Project(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Text) == "" || strings.TrimSpace(b.Engine) == "" {
		return nil, badRequest{errors.New("paste the answer and choose where it came from")}
	}
	for _, q := range p.Prompts {
		if q.ID != b.PromptID {
			continue
		}
		a := store.Answer{ID: store.NewID(), PromptID: q.ID, Prompt: q.Text, Engine: strings.TrimSpace(b.Engine), At: time.Now(), Text: b.Text, Source: "manual", Citations: []store.Citation{}}
		seen := map[string]bool{}
		for _, f := range strings.FieldsFunc(b.Sources+"\n"+b.Text, func(r rune) bool { return strings.ContainsRune(" \n\t\r()[]<>\"'", r) }) {
			f = strings.TrimRight(f, ".,;:")
			if u, err := url.Parse(f); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !seen[f] {
				seen[f] = true
				a.Citations = append(a.Citations, store.Citation{URL: f})
			}
		}
		return a, s.st.AddAnswers(p.ID, a)
	}
	return nil, badRequest{errors.New("choose which prompt this answers")}
}

type backup struct {
	Format  int            `json:"nico"`
	Project store.Project  `json:"project"`
	Answers []store.Answer `json:"answers"`
	Audits  []*site.Audit  `json:"audits"`
}

func (s *Server) importProject(w http.ResponseWriter, r *http.Request) (any, error) {
	var b backup
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<30)).Decode(&b); err != nil || b.Format != 1 {
		return nil, badRequest{errors.New("this is not a Nico backup file")}
	}
	p := b.Project
	p.ID, p.Schedule = store.NewID(), "" // never overwrite, and never start spending by itself
	if err := p.Clean(); err != nil {
		return nil, badRequest{err}
	}
	if err := s.st.SaveProject(p); err != nil {
		return nil, err
	}
	if err := s.st.AddAnswers(p.ID, b.Answers...); err != nil {
		return nil, err
	}
	for _, a := range b.Audits {
		if a != nil {
			if err := s.st.SaveAudit(p.ID, store.NewID(), a); err != nil {
				return nil, err
			}
		}
	}
	return p, nil
}

// cell stops a spreadsheet from running text that looks like a formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) (any, error) {
	p, in, au, _, err := s.load(r)
	if err != nil {
		return nil, err
	}
	slug := strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			return c
		}
		return '-'
	}, strings.ToLower(p.Brand.Name))
	name := fmt.Sprintf("%s-%s-%s", slug, time.Now().Format("2006-01-02"), r.PathValue("file"))
	attach := func(ct string) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	rows := func(rs [][]string) {
		attach("text/csv; charset=utf-8")
		_, _ = io.WriteString(w, "\ufeff") // so Excel reads accents correctly
		c := csv.NewWriter(w)
		for _, row := range rs {
			for i := range row {
				row[i] = cell(row[i])
			}
			_ = c.Write(row)
		}
		c.Flush()
	}
	switch r.PathValue("file") {
	case "report.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		if r.URL.Query().Get("download") != "" {
			attach("text/html; charset=utf-8")
		}
		return nil, report(w, p, in, au)
	case "answers.csv":
		rs := [][]string{{"Date", "Engine", "Model", "Prompt", "Brand named", "Position", "Own site cited", "Tone", "Brands named", "Sources", "Answer"}}
		for _, a := range in.Reads {
			rs = append(rs, []string{a.At.Format("2006-01-02 15:04"), a.Engine, a.Model, a.Prompt, strconv.FormatBool(a.Mentioned), strconv.Itoa(a.Rank), strconv.FormatBool(a.Cited), a.Tone, strings.Join(a.Brands, "; "), strings.Join(a.Hosts, "; "), a.Text})
		}
		rows(rs)
	case "scores.csv":
		head := []string{"Prompt", "Topic", "Score"}
		for _, e := range in.Engines {
			head = append(head, e.Engine)
		}
		rs := [][]string{head}
		for _, q := range in.Prompts {
			if q.Visible.N == 0 {
				continue
			}
			row := []string{q.Text, q.Tag, fmt.Sprintf("%.0f", q.Score)}
			for _, e := range in.Engines {
				v := ""
				if c, ok := q.Engines[e.Engine]; ok {
					v = fmt.Sprintf("%.0f", c.Score)
				}
				row = append(row, v)
			}
			rs = append(rs, row)
		}
		rows(rs)
	case "sources.csv":
		rs := [][]string{{"Site", "Belongs to", "Answers citing it", "Share of answers", "Answers that leave you out", "Engines", "Pages"}}
		for _, x := range in.Sources {
			rs = append(rs, []string{x.Host, x.Owner, strconv.Itoa(x.Answers), fmt.Sprintf("%.1f%%", x.Share), strconv.Itoa(x.Gap), strings.Join(x.Engines, "; "), strings.Join(x.URLs, " ")})
		}
		rows(rs)
	case "audit.csv":
		if au == nil {
			return nil, badRequest{errors.New("run a website audit first")}
		}
		rs := [][]string{{"Page", "Category", "Check", "Result", "Detail", "Fix", "Basis"}}
		add := func(u string, cs []site.Check) {
			for _, c := range cs {
				rs = append(rs, []string{u, c.Category, c.Title, string(c.Status), c.Detail, c.Fix, c.Basis})
			}
		}
		add("(whole site)", au.Site)
		for _, pg := range au.Pages {
			add(pg.URL, pg.Checks)
		}
		rows(rs)
	case "plan.csv":
		rs := [][]string{{"Priority", "Area", "Action", "Why", "How", "Basis", "Where"}}
		for _, a := range insight.Plan(in, au) {
			rs = append(rs, []string{a.Priority, a.Area, a.Title, a.Why, a.Fix, a.Basis, strings.Join(a.Where, " | ")})
		}
		rows(rs)
	case "backup.json":
		b := backup{Format: 1, Project: p, Audits: []*site.Audit{}}
		if b.Answers, err = s.st.Answers(p.ID); err != nil {
			return nil, err
		}
		raw, err := s.st.Audits(p.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range raw {
			var a site.Audit
			if json.Unmarshal(x, &a) == nil {
				b.Audits = append(b.Audits, &a)
			}
		}
		attach("application/json")
		return nil, json.NewEncoder(w).Encode(b)
	default:
		return nil, store.ErrNotFound
	}
	return nil, nil
}
