// Package store keeps everything in plain JSON files in one folder.
package store

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type Brand struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
	Domains []string `json:"domains"`
}

type Prompt struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Tag  string `json:"tag"`
}

type Project struct {
	ID          string    `json:"id"`
	Brand       Brand     `json:"brand"`
	Competitors []Brand   `json:"competitors"`
	Country     string    `json:"country"`  // ISO 3166-1 alpha-2, optional
	Industry    string    `json:"industry"` // key of the suggested prompt list
	Offer       string    `json:"offer"`    // what the brand sells, used in suggestions
	Prompts     []Prompt  `json:"prompts"`
	Schedule    string    `json:"schedule"` // "", "daily", "weekly"
	Engines     []string  `json:"engines"`  // LLMs used by scheduled runs
	LastRun     time.Time `json:"lastRun"`
	Created     time.Time `json:"created"`
	Demo        bool      `json:"demo,omitempty"`
}

type Citation struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

type Answer struct {
	ID        string     `json:"id"`
	PromptID  string     `json:"promptId"`
	Prompt    string     `json:"prompt"`
	Engine    string     `json:"engine"`
	Model     string     `json:"model"`
	At        time.Time  `json:"at"`
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
	Source    string     `json:"source"`        // "api", "manual" or "sample"
	Run       string     `json:"run,omitempty"` // prompt test this answer belongs to
}

type Engine struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Model   string `json:"model"`
	Key     string `json:"key"`
	BaseURL string `json:"baseUrl"`
}

type Store struct {
	Dir string
	mu  sync.Mutex
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "projects"), 0o700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

var ErrNotFound = errors.New("not found")
var idRE = regexp.MustCompile(`^[a-f0-9]{16}$`)

func (s *Store) dir(id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", ErrNotFound
	}
	return filepath.Join(s.Dir, "projects", id), nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, b)
}

// writeFile replaces a file atomically, so a crash never leaves half a file.
func writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	return nil
}

// Clean trims user input and fills in IDs.
func (p *Project) Clean() error {
	cleanBrand := func(b *Brand) {
		b.Name = strings.TrimSpace(b.Name)
		b.Aliases = cleanList(b.Aliases, false)
		b.Domains = cleanList(b.Domains, true)
	}
	cleanBrand(&p.Brand)
	if p.Brand.Name == "" {
		return errors.New("a brand name is required")
	}
	comps := []Brand{}
	for _, c := range p.Competitors {
		cleanBrand(&c)
		if c.Name != "" {
			comps = append(comps, c)
		}
	}
	p.Competitors = comps
	p.Industry, p.Offer = strings.TrimSpace(p.Industry), strings.TrimSpace(p.Offer)
	p.Country = strings.ToUpper(strings.TrimSpace(p.Country))
	if p.Country != "" && !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(p.Country) {
		return errors.New("country must be a two-letter code such as US, IN or GB")
	}
	if p.Schedule != "daily" && p.Schedule != "weekly" {
		p.Schedule = ""
	}
	if p.Engines == nil {
		p.Engines = []string{}
	}
	seen, ids := map[string]bool{}, map[string]bool{}
	prompts := []Prompt{}
	for _, q := range p.Prompts {
		q.Text, q.Tag = strings.TrimSpace(q.Text), strings.TrimSpace(q.Tag)
		k := strings.ToLower(q.Text)
		if q.Text == "" || seen[k] {
			continue
		}
		seen[k] = true
		if q.ID == "" || ids[q.ID] {
			q.ID = NewID()
		}
		ids[q.ID] = true
		prompts = append(prompts, q)
	}
	p.Prompts = prompts
	return nil
}

// CleanDomain turns "https://www.Example.com/x" into "example.com".
func CleanDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	if i := strings.Index(d, "://"); i >= 0 {
		d = d[i+3:]
	}
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	return strings.TrimPrefix(d, "www.")
}

func cleanList(in []string, domain bool) []string {
	out, seen := []string{}, map[string]bool{}
	for _, x := range in {
		x = strings.TrimSpace(x)
		if domain {
			x = CleanDomain(x)
		}
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func (s *Store) Projects() ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ents, err := os.ReadDir(filepath.Join(s.Dir, "projects"))
	if err != nil {
		return nil, err
	}
	out := []Project{}
	for _, e := range ents {
		if !e.IsDir() || !idRE.MatchString(e.Name()) {
			continue
		}
		var p Project
		err := readJSON(filepath.Join(s.Dir, "projects", e.Name(), "project.json"), &p)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

func (s *Store) Project(id string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.project(id)
}

func (s *Store) project(id string) (Project, error) {
	var p Project
	d, err := s.dir(id)
	if err != nil {
		return p, err
	}
	return p, readJSON(filepath.Join(d, "project.json"), &p)
}

func (s *Store) SaveProject(p Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveProject(p)
}

func (s *Store) saveProject(p Project) error {
	d, err := s.dir(p.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(d, "project.json"), p)
}

// UpdateProject applies fn under the lock, so concurrent edits are not lost.
func (s *Store) UpdateProject(id string, fn func(*Project) error) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.project(id)
	if err != nil {
		return p, err
	}
	if err := fn(&p); err != nil {
		return p, err
	}
	return p, s.saveProject(p)
}

func (s *Store) DeleteProject(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.dir(id)
	if err != nil {
		return err
	}
	return os.RemoveAll(d)
}

func (s *Store) AddAnswers(id string, as ...Answer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.dir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(d, "project.json")); err != nil {
		return ErrNotFound // deleted while a run was in progress
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, a := range as {
		if err := enc.Encode(a); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(filepath.Join(d, "answers.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *Store) Answers(id string) ([]Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answers(id)
}

func (s *Store) answers(id string) ([]Answer, error) {
	d, err := s.dir(id)
	if err != nil {
		return nil, err
	}
	out := []Answer{}
	f, err := os.Open(filepath.Join(d, "answers.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		var a Answer
		if json.Unmarshal(line, &a) == nil && a.ID != "" { // a torn last line is skipped
			out = append(out, a)
		}
		if err != nil {
			return out, nil
		}
	}
}

func (s *Store) DeleteAnswer(id, aid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	as, err := s.answers(id)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, a := range as {
		if a.ID != aid {
			if err := enc.Encode(a); err != nil {
				return err
			}
		}
	}
	d, _ := s.dir(id)
	return writeFile(filepath.Join(d, "answers.jsonl"), buf.Bytes())
}

// SaveAudit keeps the newest 30 audits.
func (s *Store) SaveAudit(id, aid string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.dir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(d, "project.json")); err != nil {
		return ErrNotFound
	}
	ad := filepath.Join(d, "audits")
	if err := os.MkdirAll(ad, 0o700); err != nil {
		return err
	}
	name := time.Now().UTC().Format("20060102T150405.000") + "-" + aid + ".json"
	if err := writeJSON(filepath.Join(ad, name), v); err != nil {
		return err
	}
	names := auditNames(ad)
	for len(names) > 30 {
		_ = os.Remove(filepath.Join(ad, names[0]))
		names = names[1:]
	}
	return nil
}

func auditNames(ad string) []string {
	ents, _ := os.ReadDir(ad) // sorted by name, which is by time
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	return out
}

// Audits returns raw audit documents, oldest first.
func (s *Store) Audits(id string) ([]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.dir(id)
	if err != nil {
		return nil, err
	}
	out := []json.RawMessage{}
	for _, n := range auditNames(filepath.Join(d, "audits")) {
		if b, err := os.ReadFile(filepath.Join(d, "audits", n)); err == nil && json.Valid(b) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *Store) Engines() ([]Engine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.engines()
}

func (s *Store) engines() ([]Engine, error) {
	var saved []Engine
	if err := readJSON(filepath.Join(s.Dir, "engines.json"), &saved); err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	out := DefaultEngines()
	for i := range out {
		for _, e := range saved {
			if e.ID == out[i].ID {
				e.Kind, e.Label = out[i].Kind, out[i].Label
				out[i] = e
			}
		}
	}
	return out, nil
}

// UpdateEngine changes one engine. A nil key keeps the stored key, except that
// changing the address always drops it: otherwise anyone who can edit settings
// could point the address at their own server and collect the key.
func (s *Store) UpdateEngine(id string, model, baseURL string, key *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	es, err := s.engines()
	if err != nil {
		return err
	}
	for i := range es {
		if es[i].ID != id {
			continue
		}
		e := &es[i]
		baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if e.Kind != "ollama" && e.Kind != "compatible" {
			baseURL = ""
		} else if baseURL != "" && !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
			return errors.New("the address must start with http:// or https://")
		}
		if baseURL != e.BaseURL {
			e.BaseURL, e.Key = baseURL, ""
		}
		if key != nil {
			e.Key = strings.TrimSpace(*key)
		}
		e.Model = strings.TrimSpace(model)
		return writeJSON(filepath.Join(s.Dir, "engines.json"), es)
	}
	return ErrNotFound
}

// DefaultEngines lists the supported LLMs. Model names go out of date, so the
// settings page can load the current list from each provider.
func DefaultEngines() []Engine {
	return []Engine{
		{ID: "chatgpt", Label: "ChatGPT (OpenAI)", Kind: "openai", Model: "gpt-6-luna"},
		{ID: "gemini", Label: "Gemini (Google)", Kind: "gemini", Model: "gemini-flash-latest"},
		{ID: "perplexity", Label: "Perplexity", Kind: "perplexity", Model: "sonar"},
		{ID: "claude", Label: "Claude (Anthropic)", Kind: "anthropic", Model: "claude-opus-5-6"},
		{ID: "grok", Label: "Grok (xAI)", Kind: "xai", Model: "grok-4.7"},
		{ID: "deepseek", Label: "DeepSeek", Kind: "deepseek", Model: "deepseek-v4-flash"},
		{ID: "mistral", Label: "Mistral", Kind: "mistral", Model: "mistral-large-latest"},
		{ID: "ollama", Label: "Ollama (on this computer)", Kind: "ollama", BaseURL: "http://127.0.0.1:11434"},
		{ID: "custom", Label: "Other (OpenAI-compatible)", Kind: "compatible"},
	}
}
