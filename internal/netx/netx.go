// Package netx is the only place in GeoKeep that is allowed to open outbound
// network connections. Every request is written to a local ledger, so the
// "nothing leaves your machine except what you asked for" promise can be
// checked by the person running the program. TestSingleExit enforces this.
package netx

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Entry is one outbound request. Query strings, headers and bodies are never recorded.
type Entry struct {
	At      time.Time `json:"at"`
	Purpose string    `json:"purpose"`
	Method  string    `json:"method"`
	Host    string    `json:"host"`
	Path    string    `json:"path"`
	Status  int       `json:"status"`
	Sent    int64     `json:"sent"`
	Error   string    `json:"error,omitempty"`
}

const keep = 2000

// Ledger is a bounded, file-backed list of outbound requests.
type Ledger struct {
	mu      sync.Mutex
	path    string
	entries []Entry
	writes  int
}

func OpenLedger(path string) *Ledger {
	l := &Ledger{path: path}
	f, err := os.Open(path)
	if err != nil {
		return l
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			l.entries = append(l.entries, e)
		}
	}
	if len(l.entries) > keep {
		l.entries = l.entries[len(l.entries)-keep:]
	}
	return l
}

func (l *Ledger) add(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	l.writes++
	if len(l.entries) > keep {
		l.entries = append([]Entry(nil), l.entries[len(l.entries)-keep:]...)
	}
	if l.path == "" {
		return
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	out := []Entry{e}
	if l.writes%keep == 0 { // compact now and then so the file stays bounded
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		out = l.entries
	}
	f, err := os.OpenFile(l.path, flags, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, x := range out {
		_ = enc.Encode(x)
	}
}

// Recent returns entries, newest first.
func (l *Ledger) Recent() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, 0, len(l.entries))
	for i := len(l.entries) - 1; i >= 0; i-- {
		out = append(out, l.entries[i])
	}
	return out
}

func (l *Ledger) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	if l.path == "" {
		return nil
	}
	err := os.Remove(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

type transport struct {
	base    http.RoundTripper
	ledger  *Ledger
	purpose string
	guard   bool
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	e := Entry{At: time.Now(), Purpose: t.purpose, Method: r.Method, Host: r.URL.Host, Path: r.URL.Path}
	if r.ContentLength > 0 {
		e.Sent = r.ContentLength
	}
	if t.guard {
		if err := checkHost(r.URL.Hostname()); err != nil {
			e.Error = err.Error()
			t.ledger.add(e)
			return nil, err
		}
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		e.Error = err.Error()
	} else {
		e.Status = resp.StatusCode
	}
	t.ledger.add(e)
	return resp, err
}

var ErrPrivate = errors.New("refusing to fetch a private or local network address (start GeoKeep with -allow-private to audit intranet sites)")

func isPrivate(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsUnspecified() || a.IsMulticast() || netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}

func checkHost(h string) error {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return ErrPrivate
	}
	if a, err := netip.ParseAddr(h); err == nil && isPrivate(a) {
		return ErrPrivate
	}
	return nil
}

func proxied() bool {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

// Client builds an HTTP client that records to the ledger. When guard is true
// it refuses private addresses, checked at dial time so that DNS tricks and
// redirects cannot get around it.
func Client(l *Ledger, purpose string, timeout time.Duration, guard bool) *http.Client {
	d := &net.Dialer{Timeout: 15 * time.Second}
	if guard && !proxied() {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if isPrivate(ap.Addr()) {
				return ErrPrivate
			}
			return nil
		}
	}
	base := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, n, a string) (net.Conn, error) {
			return d.DialContext(ctx, n, a)
		},
		TLSHandshakeTimeout: 15 * time.Second,
		MaxIdleConnsPerHost: 6,
		IdleConnTimeout:     30 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &http.Client{Timeout: timeout, Transport: transport{base, l, purpose, guard}}
}

// ReadAll reads at most max bytes.
func ReadAll(r io.Reader, max int64) ([]byte, error) { return io.ReadAll(io.LimitReader(r, max)) }

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := &memWriter{h: http.Header{}, code: 200}
	t.h.ServeHTTP(w, r)
	return &http.Response{StatusCode: w.code, Header: w.h, Body: io.NopCloser(strings.NewReader(w.b.String())), Request: r, ProtoMajor: 1, ProtoMinor: 1}, nil
}

type memWriter struct {
	h    http.Header
	code int
	b    strings.Builder
}

func (w *memWriter) Header() http.Header         { return w.h }
func (w *memWriter) WriteHeader(c int)           { w.code = c }
func (w *memWriter) Write(p []byte) (int, error) { return w.b.Write(p) }

// Memory returns a client that never touches the network. The sample project
// uses it to audit a pretend website.
func Memory(h http.Handler) *http.Client { return &http.Client{Transport: handlerTransport{h}} }
