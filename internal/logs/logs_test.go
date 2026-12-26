package logs

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnalyse(t *testing.T) {
	in := `203.0.113.9 - - [10/Dec/2026:10:00:00 +0000] "GET /a?email=x@y.z HTTP/1.1" 200 12 "-" "Mozilla/5.0 (compatible; GPTBot/1.2; +https://openai.com/gptbot)"
203.0.113.9 - - [10/Dec/2026:10:00:00 +0000] "GET /b HTTP/1.1" 404 12 "-" "Mozilla/5.0 (compatible; PerplexityBot/1.0)"
203.0.113.8 - - [11/Dec/2026:10:00:00 +0000] "GET /c?utm_source=chatgpt.com HTTP/2" 200 12 "-" "Mozilla/5.0 Firefox"
203.0.113.8 - - [11/Dec/2026:10:00:00 +0000] "GET /d HTTP/2" 200 12 "https://www.perplexity.ai/" "Mozilla \"q\" Firefox"
garbage
{"status":200,"ts":1765360000.5,"request":{"uri":"/e","headers":{"User-Agent":["ClaudeBot/1.0"]}}}`
	r, err := Analyse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Bots) != 3 || r.Unread != 1 || r.Lines != 6 || len(r.Referrers) != 2 || len(r.Broken) != 1 {
		t.Errorf("%+v", r)
	}
	j, _ := json.Marshal(r)
	if strings.Contains(string(j), "203.0.113") || strings.Contains(string(j), "x@y.z") {
		t.Error("personal data kept in the report")
	}
	if _, err := Analyse(strings.NewReader("nope\nnope")); err == nil {
		t.Error("unreadable file accepted")
	}
}
