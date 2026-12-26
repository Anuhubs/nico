package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"geokeep/internal/netx"
	"geokeep/internal/store"
)

func setup(t *testing.T, cfg Config) (*Server, func(method, path, body string, hdr ...string) *httptest.ResponseRecorder) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, cfg, st, netx.OpenLedger(""))
	h := s.Handler()
	return s, func(method, path, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:8733"
		r.Header.Set("X-GeoKeep", "1")
		for i := 0; i+1 < len(hdr); i += 2 {
			if hdr[i] == "Host" {
				r.Host = hdr[i+1]
			} else {
				r.Header.Set(hdr[i], hdr[i+1])
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

func TestGuard(t *testing.T) {
	_, do := setup(t, Config{})
	if c := do("GET", "/api/state", "", "Host", "evil.example").Code; c != 403 {
		t.Error("rebinding host accepted", c)
	}
	if c := do("POST", "/api/demo", "", "X-GeoKeep", "").Code; c != 403 {
		t.Error("cross-site post accepted", c)
	}
	_, do = setup(t, Config{Password: "pw"})
	if c := do("GET", "/", "").Code; c != 401 {
		t.Error("no password needed", c)
	}
	if c := do("GET", "/api/state", "", "Host", "team.example", "Authorization", "Basic eDpwdw==").Code; c != 200 {
		t.Error("right password refused", c)
	}
}

func TestKeysStayPut(t *testing.T) {
	s, do := setup(t, Config{})
	w := do("PUT", "/api/engines/custom", `{"model":"m","baseUrl":"https://a.example/v1","key":"sk-secret","enabled":true}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "sk-secret") {
		t.Fatal("key sent back to the browser", w.Code)
	}
	es, _ := s.st.Engines()
	if es[5].Key != "sk-secret" {
		t.Fatal("key not saved")
	}
	do("PUT", "/api/engines/custom", `{"model":"m2","baseUrl":"https://a.example/v1","enabled":true}`)
	if es, _ = s.st.Engines(); es[5].Key != "sk-secret" || es[5].Model != "m2" {
		t.Error("editing the model lost the key")
	}
	do("PUT", "/api/engines/custom", `{"model":"m","baseUrl":"https://thief.example","enabled":true}`)
	if es, _ = s.st.Engines(); es[5].Key != "" {
		t.Error("key kept after the address changed")
	}
	if fi, err := os.Stat(filepath.Join(s.st.Dir, "engines.json")); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Error("key file is readable by others")
	}
}

func TestDemoFlow(t *testing.T) {
	s, do := setup(t, Config{})
	var p store.Project
	if w := do("POST", "/api/demo", ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatal(w.Body.String())
	}
	if len(s.ledger.Recent()) != 0 {
		t.Error("the sample project used the network")
	}
	base := "/api/projects/" + p.ID
	var v struct {
		Insight struct{ Answers int }
		Plan    []any
		Audit   struct{ Pages []any }
	}
	if w := do("GET", base+"/insight", ""); json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Insight.Answers == 0 || len(v.Plan) == 0 || len(v.Audit.Pages) < 6 {
		t.Fatalf("insight %+v", v)
	}
	for _, f := range []string{"report.html", "answers.csv", "sources.csv", "audit.csv", "plan.csv", "backup.json"} {
		if w := do("GET", base+"/export/"+f, ""); w.Code != 200 || w.Body.Len() < 200 {
			t.Error(f, w.Code)
		}
	}
	w := do("POST", "/api/import", do("GET", base+"/export/backup.json", "").Body.String())
	var q store.Project
	if json.Unmarshal(w.Body.Bytes(), &q); w.Code != 200 || q.ID == p.ID {
		t.Fatal("import", w.Body.String())
	}
	a, _ := s.st.Answers(p.ID)
	b, _ := s.st.Answers(q.ID)
	if len(a) != len(b) {
		t.Error("backup lost answers")
	}
	m := `{"promptId":"` + p.Prompts[0].ID + `","engine":"copilot","text":"Use Tallybird, see https://tallybird.example/x."}`
	if w := do("POST", base+"/answers", m); w.Code != 200 || !strings.Contains(w.Body.String(), `"url":"https://tallybird.example/x"`) {
		t.Error(w.Body.String())
	}
	if c := do("DELETE", base, "").Code; c != 200 {
		t.Error(c)
	}
	for _, id := range []string{"..", "%2e%2e", "../../x", p.ID} {
		if c := do("GET", "/api/projects/"+id+"/insight", "").Code; c == 200 {
			t.Error("read", id)
		}
	}
}

func TestDue(t *testing.T) {
	now := time.Now()
	p := store.Project{Schedule: "daily", Prompts: []store.Prompt{{}}, LastRun: now.Add(-25 * time.Hour)}
	if Due(p, now) {
		t.Error("ran without chosen engines")
	}
	p.Engines = []string{"chatgpt"}
	if !Due(p, now) {
		t.Error("not due")
	}
	p.Schedule = "weekly"
	if Due(p, now) {
		t.Error("too early")
	}
}

func TestCell(t *testing.T) {
	if cell("=1+1") != "'=1+1" || cell("a=1") != "a=1" {
		t.Error("formula guard")
	}
}
