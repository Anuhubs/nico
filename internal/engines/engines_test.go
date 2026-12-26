package engines

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nico/internal/netx"
	"nico/internal/store"
)

func TestAsk(t *testing.T) {
	var last map[string]any
	fail := 1
	claudeTurn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		last = nil
		_ = json.Unmarshal(b, &last)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.Header.Get("Authorization")+r.Header.Get("x-api-key")+r.Header.Get("x-goog-api-key"), "bad") {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"wrong key bad-key"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/responses":
			if fail > 0 {
				fail--
				w.WriteHeader(503)
				return
			}
			if last["model"] == "grok" {
				io.WriteString(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"Try Acme."}]}],"citations":["https://a.example/"]}`)
				return
			}
			io.WriteString(w, `{"model":"gpt-x","output":[{"type":"web_search_call"},{"type":"message","content":[{"type":"output_text","text":"Try Acme.","annotations":[{"type":"url_citation","url":"https://a.example/p?utm_source=openai","title":"A"},{"type":"url_citation","url":"https://a.example/p"}]}]}]}`)
		case "/v1beta/models/g:generateContent":
			io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"hidden","thought":true},{"text":"Try Acme."}]},"groundingMetadata":{"groundingChunks":[{"web":{"uri":"https://a.example/","title":"a.example"}}]}}]}`)
		case "/chat/completions":
			io.WriteString(w, `{"model":"sonar","choices":[{"message":{"content":"Try Acme."}}],"citations":["https://a.example/"],"search_results":[{"title":"A","url":"https://a.example/"}]}`)
		case "/api/chat":
			io.WriteString(w, `{"message":{"content":"<think>x</think>Try Acme."}}`)
		case "/v1/messages":
			claudeTurn++
			if msgs, _ := last["messages"].([]any); len(msgs) != claudeTurn {
				t.Errorf("Claude turn %d carried %d messages", claudeTurn, len(msgs))
			}
			if claudeTurn == 1 {
				io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"c","stop_reason":"pause_turn","content":[{"type":"text","text":"Try "}],"usage":{"input_tokens":1,"output_tokens":1}}`)
				return
			}
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"c","stop_reason":"end_turn","content":[{"type":"text","text":"Acme.","citations":[{"type":"web_search_result_location","url":"https://a.example/","title":"A","cited_text":"x","encrypted_index":"e"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	r := New(netx.OpenLedger(""))
	for k := range hosts {
		old := hosts[k]
		hosts[k] = srv.URL
		t.Cleanup(func() { hosts[k] = old })
	}
	r.Wait = time.Millisecond
	for _, e := range []store.Engine{
		{Kind: "openai", Key: "k", Model: "gpt"}, {Kind: "gemini", Key: "k", Model: "g"}, {Kind: "perplexity", Key: "k", Model: "sonar"},
		{Kind: "perplexity", Key: "k", Model: "a/b"}, {Kind: "anthropic", Key: "k", Model: "c"}, {Kind: "xai", Key: "k", Model: "grok"}, {Kind: "deepseek", Key: "k", Model: "d"}, {Kind: "mistral", Key: "k", Model: "m"}, {Kind: "ollama", BaseURL: srv.URL, Model: "l"}, {Kind: "compatible", BaseURL: srv.URL, Model: "l"},
	} {
		res, err := r.Ask(context.Background(), e, "Best tool?", "IN")
		if err != nil {
			t.Errorf("%s: %v", e.Kind, err)
			continue
		}
		if res.Text != "Try Acme." {
			t.Errorf("%s text %q", e.Kind, res.Text)
		}
		if e.Kind != "ollama" && len(res.Citations) != 1 {
			t.Errorf("%s citations %v", e.Kind, res.Citations)
		}
		if e.Kind == "openai" && last["store"] != false {
			t.Error("OpenAI was not asked to skip storage")
		}
	}
	for _, k := range []string{"openai", "anthropic", "gemini"} {
		_, err := r.Ask(context.Background(), store.Engine{Kind: k, Key: "bad-key", Model: "g"}, "q", "")
		if err == nil || strings.Contains(err.Error(), "bad-key") || !strings.Contains(err.Error(), "401") {
			t.Errorf("%s: %v", k, err)
		}
	}
	if len(r.Ledger.Recent()) < 10 {
		t.Error("requests missing from the ledger")
	}
}
