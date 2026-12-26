package netx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Every outbound request must go through this package.
func TestSingleExit(t *testing.T) {
	bad := regexp.MustCompile(`http\.(Get\b|Post\b|PostForm|Head\b|DefaultClient|DefaultTransport|Client\{|Transport\{)|net\.Dial|tls\.Dial`)
	root := "../.."
	n := 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.Contains(p, "netx") {
			return nil
		}
		n++
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if m := bad.Find(b); m != nil {
			t.Errorf("%s uses %q: outbound traffic must use netx.Client so it is logged", p, m)
		}
		return nil
	})
	if err != nil || n < 5 {
		t.Fatalf("walk: %v, %d files", err, n)
	}
}

func TestLedgerAndGuard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	p := filepath.Join(t.TempDir(), "n.jsonl")
	l := OpenLedger(p)
	r, err := Client(l, "test", time.Second, false).Get(srv.URL + "/a?secret=1")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if _, err := Client(l, "test", time.Second, true).Get(srv.URL); !errors.Is(err, ErrPrivate) {
		t.Fatalf("guard did not refuse loopback: %v", err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "secret") {
		t.Error("query string reached the ledger")
	}
	if got := OpenLedger(p).Recent(); len(got) != 2 || got[1].Path != "/a" {
		t.Errorf("ledger = %+v", got)
	}
}
