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

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"geokeep/internal/netx"
	"geokeep/internal/store"
)

type Result struct {
	Text      string
	Model     string
	Citations []store.Citation
}

// Hosts can be replaced in tests.
type Hosts struct{ OpenAI, Gemini, Perplexity, Anthropic string }

var DefaultHosts = Hosts{"https://api.openai.com", "https://generativelanguage.googleapis.com", "https://api.perplexity.ai", "https://api.anthropic.com"}

type Runner struct {
	Ledger *netx.Ledger
	Hosts  Hosts
	Wait   time.Duration // first retry delay
}

func New(l *netx.Ledger) *Runner { return &Runner{l, DefaultHosts, 2 * time.Second} }

// Ready explains what is missing, or returns nil.
func Ready(e store.Engine) error {
	switch {
	case e.Model == "":
		return fmt.Errorf("%s: choose a model in Settings", e.Label)
	case e.Kind == "ollama" || e.Kind == "compatible":
		if e.BaseURL == "" {
			return fmt.Errorf("%s: enter its address in Settings", e.Label)
		}
	case e.Key == "":
		return fmt.Errorf("%s: add your API key in Settings", e.Label)
	}
	return nil
}

func (r *Runner) Ask(ctx context.Context, e store.Engine, question, country string) (Result, error) {
	if err := Ready(e); err != nil {
		return Result{}, err
	}
	var res Result
	var err error
	switch e.Kind {
	case "openai":
		res, err = r.openai(ctx, e, question, country)
	case "anthropic":
		res, err = r.anthropic(ctx, e, question, country)
	case "gemini":
		res, err = r.gemini(ctx, e, question)
	case "perplexity":
		if strings.Contains(e.Model, "/") {
			res, err = r.pplxAgent(ctx, e, question, country)
		} else {
			res, err = r.chat(ctx, e, r.Hosts.Perplexity, question, country)
		}
	case "ollama":
		res, err = r.ollama(ctx, e, question)
	case "compatible":
		res, err = r.chat(ctx, e, e.BaseURL, question, "")
	default:
		err = fmt.Errorf("unknown engine kind %q", e.Kind)
	}
	if err != nil {
		return res, scrub(err, e.Key)
	}
	if strings.TrimSpace(res.Text) == "" {
		return res, errors.New("the engine returned an empty answer")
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
		hint = " (check the API key in Settings)"
	case 404:
		hint = " (check the model name in Settings)"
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

func location(country string) m { return m{"type": "approximate", "country": country} }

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
		Results []struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"results"`
	} `json:"output"`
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
		for _, x := range o.Results {
			searched = append(searched, store.Citation{URL: x.URL, Title: x.Title})
		}
	}
	if len(res.Citations) == 0 {
		res.Citations = searched
	}
	return res, nil
}

func (r *Runner) openai(ctx context.Context, e store.Engine, q, country string) (Result, error) {
	tool := m{"type": "web_search"}
	if country != "" {
		tool["user_location"] = location(country)
	}
	var v responsesReply
	// store:false asks OpenAI not to keep the response for later retrieval.
	err := r.call(ctx, e, "POST", r.Hosts.OpenAI+"/v1/responses", bearer(e.Key), m{"model": e.Model, "input": q, "tools": []m{tool}, "store": false}, &v)
	if err != nil {
		return Result{}, err
	}
	return v.result()
}

func (r *Runner) pplxAgent(ctx context.Context, e store.Engine, q, country string) (Result, error) {
	tool := m{"type": "web_search"}
	if country != "" {
		tool["user_location"] = m{"country": country}
	}
	var v responsesReply
	err := r.call(ctx, e, "POST", r.Hosts.Perplexity+"/v1/responses", bearer(e.Key), m{"model": e.Model, "input": q, "tools": []m{tool}, "store": false}, &v)
	if err != nil {
		return Result{}, err
	}
	return v.result()
}

func (r *Runner) chat(ctx context.Context, e store.Engine, base, q, country string) (Result, error) {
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
	if err := r.call(ctx, e, "POST", base+"/chat/completions", bearer(e.Key), in, &v); err != nil {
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
	u := r.Hosts.Gemini + "/v1beta/models/" + url.PathEscape(strings.TrimPrefix(e.Model, "models/")) + ":generateContent"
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

func (r *Runner) claude(e store.Engine) anthropic.Client {
	// WithoutEnvironmentDefaults: only the key typed into Settings is ever used.
	return anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithBaseURL(r.Hosts.Anthropic),
		option.WithAPIKey(e.Key), option.WithHTTPClient(r.client(e)))
}

func (r *Runner) anthropic(ctx context.Context, e store.Engine, q, country string) (Result, error) {
	client := r.claude(e)
	// "direct" keeps search as a plain tool call, which also works on smaller models.
	search := anthropic.WebSearchTool20260318Param{MaxUses: anthropic.Int(5), AllowedCallers: []string{"direct"}}
	if country != "" {
		search.UserLocation = anthropic.UserLocationParam{Country: anthropic.String(country)}
	}
	params := anthropic.MessageNewParams{
		Model: e.Model, MaxTokens: 16000,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(q))},
		Tools:    []anthropic.ToolUnionParam{{OfWebSearchTool20260318: &search}},
	}
	res := Result{}
	for turn := 0; turn < 5; turn++ {
		msg, err := client.Messages.New(ctx, params)
		if err != nil {
			var ae *anthropic.Error
			if errors.As(err, &ae) {
				return res, httpError("api.anthropic.com", ae.StatusCode, []byte(ae.RawJSON()))
			}
			return res, err
		}
		res.Model = string(msg.Model)
		for _, b := range msg.Content {
			if t, ok := b.AsAny().(anthropic.TextBlock); ok {
				res.Text += t.Text
				for _, c := range t.Citations {
					if c.URL != "" {
						res.Citations = append(res.Citations, store.Citation{URL: c.URL, Title: c.Title})
					}
				}
			}
		}
		switch msg.StopReason {
		case anthropic.StopReasonPauseTurn:
			params.Messages = append(params.Messages, msg.ToParam())
			continue
		case anthropic.StopReasonRefusal:
			// No fallback model on purpose: an answer from another model would
			// be recorded under the wrong name.
			return res, errors.New("the model declined to answer this question")
		}
		return res, nil
	}
	return res, errors.New("the search did not finish")
}

// Models lists the model names the user's key can use.
func (r *Runner) Models(ctx context.Context, e store.Engine) ([]string, error) {
	var ids []string
	var err error
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	switch e.Kind {
	case "openai":
		err = r.call(ctx, e, "GET", r.Hosts.OpenAI+"/v1/models", bearer(e.Key), nil, &v)
	case "perplexity":
		if err = r.call(ctx, e, "GET", r.Hosts.Perplexity+"/v1/models", bearer(e.Key), nil, &v); err == nil {
			ids = append(ids, "sonar", "sonar-pro")
		}
	case "gemini":
		err = r.call(ctx, e, "GET", r.Hosts.Gemini+"/v1beta/models?pageSize=1000", map[string]string{"x-goog-api-key": e.Key}, nil, &v)
	case "ollama":
		err = r.call(ctx, e, "GET", e.BaseURL+"/api/tags", bearer(e.Key), nil, &v)
	case "compatible":
		err = r.call(ctx, e, "GET", e.BaseURL+"/models", bearer(e.Key), nil, &v)
	case "anthropic":
		c := r.claude(e)
		it := c.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
		for it.Next() {
			ids = append(ids, it.Current().ID)
		}
		err = it.Err()
	}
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
