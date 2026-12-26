// GeoKeep shows how visible a brand is in AI answers. It runs on your own
// computer and has no account, no telemetry and no update check.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"geokeep/internal/engines"
	"geokeep/internal/netx"
	"geokeep/internal/server"
	"geokeep/internal/site"
	"geokeep/internal/store"
)

var version = "dev"

const usage = `GeoKeep %s

  geokeep                    start the app and open it in your browser
  geokeep audit <address>    audit a website and print the result
  geokeep run <brand>        ask all questions of a project once (for cron)
  geokeep version

Add -h after a command to see its options.
`

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "":
		err = serve(args)
	case "audit":
		err = audit(args)
	case "run":
		err = run(args)
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, usage, version)
		os.Exit(2)
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "Error:", err)
		if cmd == "" && runtime.GOOS == "windows" {
			time.Sleep(10 * time.Second) // keep the window open long enough to read
		}
		os.Exit(1)
	}
}

func dataFlag(f *flag.FlagSet) *string {
	def := "geokeep-data"
	if d, err := os.UserConfigDir(); err == nil {
		def = filepath.Join(d, "GeoKeep")
	}
	// Portable mode: a geokeep-data folder next to the program wins.
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "geokeep-data")
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			def = p
		}
	}
	return f.String("data", def, "folder that holds your data")
}

func open(dir string) (*store.Store, *netx.Ledger, error) {
	st, err := store.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	return st, netx.OpenLedger(filepath.Join(dir, "network.jsonl")), nil
}

func newFlags(name, tail string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintf(f.Output(), "Usage: %s\n", tail)
		f.PrintDefaults()
	}
	return f
}

func serve(args []string) error {
	f := newFlags("geokeep", "geokeep [options]")
	data := dataFlag(f)
	addr := f.String("addr", "", "address to listen on (default 127.0.0.1:8733; use 0.0.0.0:8733 to share with your team)")
	password := f.String("password", os.Getenv("GEOKEEP_PASSWORD"), "password for shared use (or set GEOKEEP_PASSWORD)")
	noOpen := f.Bool("no-open", false, "do not open the browser")
	private := f.Bool("allow-private", false, "allow audits of intranet and localhost addresses")
	if err := f.Parse(args); err != nil {
		return err
	}
	st, l, err := open(*data)
	if err != nil {
		return err
	}
	want := *addr
	if want == "" {
		want = "127.0.0.1:8733"
	}
	host, _, err := net.SplitHostPort(want)
	if err != nil {
		return fmt.Errorf("bad -addr: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) && *password == "" {
		return errors.New("sharing GeoKeep on a network needs a password: add -password or set GEOKEEP_PASSWORD")
	}
	note := filepath.Join(*data, "running")
	ln, err := net.Listen("tcp", want)
	if err != nil && *addr == "" {
		if b, rerr := os.ReadFile(note); rerr == nil && string(b) == want {
			fmt.Println("GeoKeep is already running. Opening http://" + want)
			if !*noOpen {
				browser("http://" + want)
			}
			return nil
		}
		ln, err = net.Listen("tcp", "127.0.0.1:0") // another program has the port
	}
	if err != nil {
		return err
	}
	_ = os.WriteFile(note, []byte(ln.Addr().String()), 0o600)
	defer os.Remove(note)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := server.New(ctx, server.Config{Version: version, Password: *password, AllowPrivate: *private}, st, l)
	hs := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	url := "http://" + ln.Addr().String()
	fmt.Printf("GeoKeep %s is running at %s\nYour data is in %s\nClose this window or press Ctrl+C to stop.\n", version, url, *data)
	if !*noOpen {
		browser(url)
	}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(c)
	}()
	if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func browser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

// parseMixed lets options come before or after the one plain argument.
func parseMixed(f *flag.FlagSet, args []string) (string, error) {
	if err := f.Parse(args); err != nil {
		return "", err
	}
	name := f.Arg(0)
	if f.NArg() > 1 {
		if err := f.Parse(f.Args()[1:]); err != nil {
			return "", err
		}
	}
	if name == "" || f.NArg() > 1 {
		f.Usage()
		return "", errors.New("expected one argument (put names with spaces in quotes)")
	}
	return name, nil
}

func audit(args []string) error {
	f := newFlags("audit", "geokeep audit <address> [options]")
	pages := f.Int("pages", 25, "most pages to read")
	asJSON := f.Bool("json", false, "print the full result as JSON")
	min := f.Int("min", 0, "exit with an error if the score is lower (for build pipelines)")
	probe := f.Bool("probe", false, "also request the homepage under AI crawler names, to spot firewall blocks (own sites only)")
	private := f.Bool("allow-private", false, "allow intranet and localhost addresses")
	u, err := parseMixed(f, args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a, err := site.Run(ctx, netx.Client(netx.OpenLedger(""), "Website audit", 30*time.Second, !*private), site.Options{URL: u, MaxPages: *pages, ProbeUA: *probe}, nil)
	if err != nil {
		return err
	}
	if *asJSON {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		if err := e.Encode(a); err != nil {
			return err
		}
	} else {
		fmt.Printf("%s  score %d/100, %d pages\n", a.URL, a.Score, len(a.Pages))
		for _, n := range a.Notes {
			fmt.Println("Note:", n)
		}
		for _, c := range a.Site {
			if c.Status != site.NA {
				fmt.Printf("  %-4s %-32s %s\n", c.Status, c.Title, c.Detail)
			}
		}
		for _, p := range a.Pages {
			fmt.Printf("\n%3d  %s\n", p.Score, p.URL)
			for _, c := range p.Checks {
				if c.Status == site.Fail || c.Status == site.Warn {
					fmt.Printf("  %-4s %-32s %s\n", c.Status, c.Title, c.Detail)
				}
			}
		}
	}
	if a.Score < *min {
		return fmt.Errorf("score %d is below %d", a.Score, *min)
	}
	return nil
}

func run(args []string) error {
	f := newFlags("run", "geokeep run <brand> [options]")
	data := dataFlag(f)
	samples := f.Int("samples", 1, "times to ask each question")
	eng := f.String("engines", "", "comma-separated engines, such as chatgpt,gemini (default: all that are switched on)")
	name, err := parseMixed(f, args)
	if err != nil {
		return err
	}
	st, l, err := open(*data)
	if err != nil {
		return err
	}
	ps, err := st.Projects()
	if err != nil {
		return err
	}
	o := server.RunOptions{Samples: *samples}
	if *eng != "" {
		o.Engines = strings.Split(*eng, ",")
	}
	for _, p := range ps {
		if strings.EqualFold(p.Brand.Name, name) || p.ID == name {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return server.RunPrompts(ctx, st, engines.New(l), p, o, func(d, t int, err error) {
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				fmt.Printf("%d of %d\n", d, t)
			})
		}
	}
	return fmt.Errorf("no project called %q", name)
}
