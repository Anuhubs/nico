// Package engines asks a question to an AI service, using the user's own key,
// and returns the answer with its cited sources.
//
// The question is sent exactly as written, with no system prompt and no brand
// or project details, so the answer is as close as an API can get to what a
// customer would see, and the provider does not learn who is asking about whom.
package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"nico/internal/netx"
	"nico/internal/store"
)

type Result struct {
	Text      string
	Model     string
	Citations []store.Citation
}

var hosts = map[string]string{
	"openai": "https://api.openai.com", "gemini": "https://generativelanguage.googleapis.com", "perplexity": "https://api.perplexity.ai",
	"anthropic": "https://api.anthropic.com", "xai": "https://api.x.ai", "deepseek": "https://api.deepseek.com", "mistral": "https://api.mistral.ai/v1",
}

type Runner struct {
	Ledger *netx.Ledger
	Wait   time.Duration // first retry delay
}

func New(l *netx.Ledger) *Runner { return &Runner{l, 2 * time.Second} }

// Ready explains what is missing, or returns nil.
func Ready(e store.Engine) error {
	switch {
	case e.Model == "":
		return fmt.Errorf("%s: choose a model on the LLMs page", e.Label)
	case e.Kind == "ollama" || e.Kind == "compatible":
		if e.BaseURL == "" {
			return fmt.Errorf("%s: enter its address on the LLMs page", e.Label)
		}
	case e.Key == "":
		return fmt.Errorf("%s: add your API key on the LLMs page", e.Label)
	}
	return nil
}

func (r *Runner) Ask(ctx context.Context, e store.Engine, question, country string) (Result, error) {
	if err := Ready(e); err != nil {
		return Result{}, err
	}
	if h := hosts[e.Kind]; h != "" {
		e.BaseURL = h
	}
	var res Result
	var err error
	switch e.Kind {
	case "openai", "xai":
		res, err = r.responses(ctx, e, question, m{"type": "approximate", "country": country})
	case "anthropic":
		res, err = r.anthropic(ctx, e, question, country)
	case "gemini":
		res, err = r.gemini(ctx, e, question)
	case "perplexity":
		if strings.Contains(e.Model, "/") {
			res, err = r.responses(ctx, e, question, m{"country": country})
		} else {
			res, err = r.chat(ctx, e, question, country)
		}
	case "ollama":
		res, err = r.ollama(ctx, e, question)
	default:
		res, err = r.chat(ctx, e, question, country)
	}
	if err != nil {
		return res, scrub(err, e.Key)
	}
	if strings.TrimSpace(res.Text) == "" {
		return res, errors.New("the LLM returned an empty answer")
	}
	if res.Model == "" {
		res.Model = e.Model
	}
	res.Citations = dedupe(res.Citations)
	return res, nil
}

// scrub makes sure a key never ends up in an error message on screen.
func scrub(err error, key string) error {
	if key != "" && strings.Contains(err.Error(), key) {
		return errors.New(strings.ReplaceAll(err.Error(), key, "[key]"))
	}
	return err
}

func dedupe(in []store.Citation) []store.Citation {
	out, seen := []store.Citation{}, map[string]bool{}
	for _, c := range in {
		if u, err := url.Parse(c.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			q := u.Query()
			q.Del("utm_source")
			u.RawQuery = q.Encode()
			u.Fragment = ""
			c.URL = u.String()
			if !seen[c.URL] {
				seen[c.URL] = true
				out = append(out, c)
			}
		}
	}
	return out
}

func (r *Runner) client(e store.Engine) *http.Client {
	return netx.Client(r.Ledger, "Ask "+e.Label, 5*time.Minute, false)
}

func (r *Runner) call(ctx context.Context, e store.Engine, method, u string, hdr map[string]string, in, out any) error {
	var body []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = b
	}
	c := r.client(e)
	wait := r.Wait
	for try := 0; ; try++ {
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		b, rerr := netx.ReadAll(resp.Body, 20<<20)
		resp.Body.Close()
		if rerr != nil && rerr != io.EOF {
			return rerr
		}
		if resp.StatusCode/100 == 2 {
			if err := json.Unmarshal(b, out); err != nil {
				return fmt.Errorf("unexpected reply from %s: %w", req.URL.Host, err)
			}
			return nil
		}
		if (resp.StatusCode == 429 || resp.StatusCode >= 500) && try < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			wait *= 3
			continue
		}
		return httpError(req.URL.Host, resp.StatusCode, b)
	}
}

func httpError(host string, code int, b []byte) error {
	var m struct {
		Error any `json:"error"`
	}
	msg := ""
	if json.Unmarshal(b, &m) == nil {
		switch x := m.Error.(type) {
		case string:
			msg = x
		case map[string]any:
			msg, _ = x["message"].(string)
		}
	}
	if msg == "" {
		msg = string(b)
	}
	if rs := []rune(strings.Join(strings.Fields(msg), " ")); len(rs) > 300 {
		msg = string(rs[:300])
	}
	hint := ""
	switch code {
	case 401, 403:
		hint = " (check the API key on the LLMs page)"
	case 404:
		hint = " (check the model name on the LLMs page)"
	case 429:
		hint = " (rate limit or no credit left)"
	}
	return fmt.Errorf("%s answered %d%s: %s", host, code, hint, msg)
}

func bearer(k string) map[string]string {
	if k == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + k}
}

type m = map[string]any

type responsesReply struct {
	Model string `json:"model"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			Refusal     string `json:"refusal"`
			Annotations []struct {
				Type  string `json:"type"`
				URL   string `json:"url"`
				Title string `json:"title"`
			} `json:"annotations"`
		} `json:"content"`
		Results []store.Citation `json:"results"` // Perplexity
		Action  struct {
			Sources []store.Citation `json:"sources"`
		} `json:"action"`
	} `json:"output"`
	Citations []string `json:"citations"` // xAI
}

func (v responsesReply) result() (Result, error) {
	if v.Error != nil && v.Error.Message != "" {
		return Result{}, errors.New(v.Error.Message)
	}
	res := Result{Model: v.Model}
	var searched []store.Citation
	for _, o := range v.Output {
		for _, c := range o.Content {
			res.Text += c.Text + c.Refusal
			for _, a := range c.Annotations {
				if a.URL != "" {
					res.Citations = append(res.Citations, store.Citation{URL: a.URL, Title: a.Title})
				}
			}
		}
		searched = append(append(searched, o.Results...), o.Action.Sources...)
	}
	for _, u := range v.Citations {
		searched = append(searched, store.Citation{URL: u})
	}
	if len(res.Citations) == 0 {
		res.Citations = searched
	}
	return res, nil
}

// responses covers the services that share OpenAI's Responses format.
func (r *Runner) responses(ctx context.Context, e store.Engine, q string, location m) (Result, error) {
	tool := m{"type": "web_search"}
	if location["country"] != "" && e.Kind != "xai" {
		tool["user_location"] = location
	}
	var v responsesReply
	// store:false asks the provider not to keep the response for later retrieval.
	err := r.call(ctx, e, "POST", e.BaseURL+"/v1/responses", bearer(e.Key), m{"model": e.Model, "input": q, "tools": []m{tool}, "store": false}, &v)
	if err != nil {
		return Result{}, err
	}
	return v.result()
}

func (r *Runner) chat(ctx context.Context, e store.Engine, q, country string) (Result, error) {
	in := m{"model": e.Model, "messages": []m{{"role": "user", "content": q}}}
	if e.Kind == "perplexity" && country != "" {
		in["web_search_options"] = m{"user_location": m{"country": country}}
	}
	var v struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content     string `json:"content"`
				Annotations []struct {
					Cite struct {
						URL   string `json:"url"`
						Title string `json:"title"`
					} `json:"url_citation"`
				} `json:"annotations"`
			} `json:"message"`
		} `json:"choices"`
		Citations     []string         `json:"citations"`
		SearchResults []store.Citation `json:"search_results"`
	}
	if err := r.call(ctx, e, "POST", e.BaseURL+"/chat/completions", bearer(e.Key), in, &v); err != nil {
		return Result{}, err
	}
	res := Result{Model: v.Model, Citations: v.SearchResults}
	if len(v.Choices) > 0 {
		res.Text = v.Choices[0].Message.Content
		for _, a := range v.Choices[0].Message.Annotations {
			res.Citations = append(res.Citations, store.Citation{URL: a.Cite.URL, Title: a.Cite.Title})
		}
	}
	for _, c := range v.Citations {
		res.Citations = append(res.Citations, store.Citation{URL: c})
	}
	return res, nil
}

func (r *Runner) gemini(ctx context.Context, e store.Engine, q string) (Result, error) {
	var v struct {
		ModelVersion string `json:"modelVersion"`
		Candidates   []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			Grounding struct {
				Chunks []struct {
					Web struct {
						URI   string `json:"uri"`
						Title string `json:"title"`
					} `json:"web"`
				} `json:"groundingChunks"`
			} `json:"groundingMetadata"`
		} `json:"candidates"`
	}
	u := e.BaseURL + "/v1beta/models/" + url.PathEscape(strings.TrimPrefix(e.Model, "models/")) + ":generateContent"
	in := m{"contents": []m{{"role": "user", "parts": []m{{"text": q}}}}, "tools": []m{{"google_search": m{}}}}
	if err := r.call(ctx, e, "POST", u, map[string]string{"x-goog-api-key": e.Key}, in, &v); err != nil {
		return Result{}, err
	}
	res := Result{Model: v.ModelVersion}
	if len(v.Candidates) > 0 {
		c := v.Candidates[0]
		for _, p := range c.Content.Parts {
			if !p.Thought {
				res.Text += p.Text
			}
		}
		for _, g := range c.Grounding.Chunks {
			res.Citations = append(res.Citations, store.Citation{URL: g.Web.URI, Title: g.Web.Title})
		}
	}
	return res, nil
}

func (r *Runner) ollama(ctx context.Context, e store.Engine, q string) (Result, error) {
	var v struct {
		Model   string `json:"model"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	err := r.call(ctx, e, "POST", e.BaseURL+"/api/chat", bearer(e.Key), m{"model": e.Model, "stream": false, "messages": []m{{"role": "user", "content": q}}}, &v)
	text := v.Message.Content
	if i := strings.LastIndex(text, "</think>"); i >= 0 { // some local models print their reasoning
		text = text[i+len("</think>"):]
	}
	return Result{Text: text, Model: v.Model}, err
}

func anthropicHeaders(key string) map[string]string {
	return map[string]string{"x-api-key": key, "anthropic-version": "2026-10-21"}
}

func (r *Runner) anthropic(ctx context.Context, e store.Engine, q, country string) (Result, error) {
	// "direct" keeps search as a plain tool call, which also works on smaller models.
	search := m{"type": "web_search_20260318", "name": "web_search", "max_uses": 5, "allowed_callers": []string{"direct"}}
	if country != "" {
		search["user_location"] = m{"type": "approximate", "country": country}
	}
	messages := []m{{"role": "user", "content": q}}
	res := Result{}
	for range 5 {
		var v struct {
			Model   string          `json:"model"`
			Stop    string          `json:"stop_reason"`
			Content json.RawMessage `json:"content"`
		}
		in := m{"model": e.Model, "max_tokens": 16000, "messages": messages, "tools": []m{search}}
		if err := r.call(ctx, e, "POST", e.BaseURL+"/v1/messages", anthropicHeaders(e.Key), in, &v); err != nil {
			return res, err
		}
		var blocks []struct {
			Type      string           `json:"type"`
			Text      string           `json:"text"`
			Citations []store.Citation `json:"citations"`
		}
		if err := json.Unmarshal(v.Content, &blocks); err != nil {
			return res, err
		}
		res.Model = v.Model
		for _, b := range blocks {
			if b.Type == "text" {
				res.Text += b.Text
				res.Citations = append(res.Citations, b.Citations...)
			}
		}
		switch v.Stop {
		case "pause_turn": // a long search: send the partial turn back to continue it
			messages = append(messages, m{"role": "assistant", "content": v.Content})
		case "refusal":
			return res, errors.New("the model declined to answer this prompt")
		default:
			return res, nil
		}
	}
	return res, errors.New("the search did not finish")
}

// Models lists the model names the user's key can use.
func (r *Runner) Models(ctx context.Context, e store.Engine) ([]string, error) {
	var ids []string
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if h := hosts[e.Kind]; h != "" {
		e.BaseURL = h
	}
	path, hdr := "/models", bearer(e.Key)
	switch e.Kind {
	case "openai", "xai", "perplexity":
		path = "/v1/models"
	case "anthropic":
		path, hdr = "/v1/models?limit=1000", anthropicHeaders(e.Key)
	case "gemini":
		path, hdr = "/v1beta/models?pageSize=1000", map[string]string{"x-goog-api-key": e.Key}
	case "ollama":
		path = "/api/tags"
	}
	if e.Kind == "perplexity" {
		ids = append(ids, "sonar", "sonar-pro")
	}
	err := r.call(ctx, e, "GET", e.BaseURL+path, hdr, nil, &v)
	if err != nil {
		return nil, scrub(err, e.Key)
	}
	for _, x := range v.Data {
		ids = append(ids, x.ID)
	}
	for _, x := range v.Models {
		ok := e.Kind == "ollama"
		for _, g := range x.Methods {
			ok = ok || g == "generateContent"
		}
		if ok {
			ids = append(ids, strings.TrimPrefix(x.Name, "models/"))
		}
	}
	sort.Strings(ids)
	return ids, nil
}
