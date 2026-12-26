package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"geokeep/internal/engines"
	"geokeep/internal/netx"
	"geokeep/internal/site"
	"geokeep/internal/store"
)

type Job struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Project string   `json:"project"`
	State   string   `json:"state"` // running, done, failed, cancelled
	Done    int      `json:"done"`
	Total   int      `json:"total"`
	Saved   int      `json:"saved"`
	Note    string   `json:"note"`
	Errors  []string `json:"errors"`
	cancel  context.CancelFunc
	ended   time.Time
}

type jobs struct {
	mu sync.Mutex
	m  map[string]*Job
}

var errBusy = errors.New("this project already has a task of that kind running")

func (j *jobs) start(kind, project string, fn func(ctx context.Context, set func(func(*Job))) error) (Job, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for id, x := range j.m {
		if x.State == "running" && x.Kind == kind && x.Project == project {
			return Job{}, errBusy
		}
		if x.State != "running" && time.Since(x.ended) > time.Hour {
			delete(j.m, id)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &Job{ID: store.NewID(), Kind: kind, Project: project, State: "running", Errors: []string{}, cancel: cancel}
	j.m[job.ID] = job
	set := func(f func(*Job)) {
		j.mu.Lock()
		defer j.mu.Unlock()
		f(job)
	}
	go func() {
		defer cancel()
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("internal error: %v", r)
				}
			}()
			return fn(ctx, set)
		}()
		set(func(x *Job) {
			x.ended = time.Now()
			switch {
			case ctx.Err() != nil:
				x.State = "cancelled"
			case err != nil:
				x.State = "failed"
				x.Errors = append(x.Errors, err.Error())
			default:
				x.State = "done"
			}
		})
	}()
	return *job, nil
}

func (j *jobs) get(id string) (Job, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	x, ok := j.m[id]
	if !ok {
		return Job{}, false
	}
	c := *x
	c.Errors = append([]string{}, x.Errors...)
	return c, true
}

func (j *jobs) running(project string) []Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := []Job{}
	for _, x := range j.m {
		if x.Project == project && x.State == "running" {
			out = append(out, *x)
		}
	}
	return out
}

func (j *jobs) stop(id string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if x := j.m[id]; x != nil {
		x.cancel()
	}
}

// RunOptions selects what a prompt run covers. Empty lists mean "all".
type RunOptions struct {
	Engines []string `json:"engines"`
	Prompts []string `json:"prompts"`
	Samples int      `json:"samples"`
}

func in(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// RunPrompts asks every selected engine every selected question. Each answer is
// saved as soon as it arrives, so stopping halfway keeps what was paid for.
func RunPrompts(ctx context.Context, st *store.Store, r *engines.Runner, p store.Project, o RunOptions, report func(done, total int, err error)) error {
	es, err := st.Engines()
	if err != nil {
		return err
	}
	if o.Samples < 1 {
		o.Samples = 1
	}
	if o.Samples > 10 {
		o.Samples = 10
	}
	var use []store.Engine
	for _, e := range es {
		if e.Enabled && (len(o.Engines) == 0 || in(o.Engines, e.ID)) {
			if err := engines.Ready(e); err != nil {
				return err
			}
			use = append(use, e)
		}
	}
	var qs []store.Prompt
	for _, q := range p.Prompts {
		if len(o.Prompts) == 0 || in(o.Prompts, q.ID) {
			qs = append(qs, q)
		}
	}
	if len(use) == 0 {
		return errors.New("no AI engine is switched on. Add one in Settings, or paste answers in by hand")
	}
	if len(qs) == 0 {
		return errors.New("add at least one question first")
	}
	total := len(use) * len(qs) * o.Samples
	report(0, total, nil)
	var mu sync.Mutex
	done, good := 0, 0
	var wg sync.WaitGroup
	for _, e := range use {
		workers := 3
		if e.Kind == "ollama" {
			workers = 1
		}
		ch := make(chan store.Prompt)
		fails := 0 // consecutive failures for this engine
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for q := range ch {
					mu.Lock()
					skip := fails >= 5
					mu.Unlock()
					var err error
					if skip {
						err = fmt.Errorf("%s: skipped after 5 failures in a row", e.Label)
					} else if ctx.Err() == nil {
						var res engines.Result
						res, err = r.Ask(ctx, e, q.Text, p.Country)
						if err == nil {
							err = st.AddAnswers(p.ID, store.Answer{ID: store.NewID(), PromptID: q.ID, Prompt: q.Text, Engine: e.ID, Model: res.Model, At: time.Now(), Text: res.Text, Citations: res.Citations, Source: "api"})
						}
						if err != nil {
							err = fmt.Errorf("%s: %w", e.Label, err)
						}
					}
					mu.Lock()
					if err != nil {
						fails++
					} else if ctx.Err() == nil {
						fails = 0
						good++
					}
					done++
					if ctx.Err() == nil {
						report(done, total, err)
					}
					mu.Unlock()
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(ch)
			for range o.Samples {
				for _, q := range qs {
					select {
					case ch <- q:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if good == 0 {
		return errors.New("no answer was collected")
	}
	return nil
}

func (s *Server) startRun(p store.Project, o RunOptions) (Job, error) {
	return s.jobs.start("run", p.ID, func(ctx context.Context, set func(func(*Job))) error {
		// Recorded first, so a failing schedule waits for its next turn
		// instead of retrying (and paying) every minute.
		if _, err := s.st.UpdateProject(p.ID, func(x *store.Project) error { x.LastRun = time.Now(); return nil }); err != nil {
			return err
		}
		return RunPrompts(ctx, s.st, s.runner, p, o, func(done, total int, err error) {
			set(func(j *Job) {
				j.Done, j.Total, j.Note = done, total, "Asking questions"
				if err != nil {
					if m := err.Error(); len(j.Errors) < 20 && !in(j.Errors, m) {
						j.Errors = append(j.Errors, m)
					}
				} else if done > 0 {
					j.Saved++
				}
			})
		})
	})
}

func (s *Server) startAudit(p store.Project, o site.Options) (Job, error) {
	return s.jobs.start("audit", p.ID, func(ctx context.Context, set func(func(*Job))) error {
		c := netx.Client(s.ledger, "Website audit", 30*time.Second, !s.cfg.AllowPrivate)
		a, err := site.Run(ctx, c, o, func(d, t int, note string) { set(func(j *Job) { j.Done, j.Total, j.Note = d, t, note }) })
		if err != nil {
			return err
		}
		a.ID = store.NewID()
		return s.st.SaveAudit(p.ID, a.ID, a)
	})
}

// schedule starts due runs while the program is open.
func (s *Server) schedule(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		ps, err := s.st.Projects()
		if err != nil {
			continue
		}
		for _, p := range ps {
			if Due(p, time.Now()) {
				_, _ = s.startRun(p, RunOptions{Engines: p.Engines})
			}
		}
	}
}

// Due reports whether a scheduled run should start. It needs engines to be
// chosen explicitly, so a schedule never spends money on a surprise provider.
func Due(p store.Project, now time.Time) bool {
	if len(p.Engines) == 0 || len(p.Prompts) == 0 {
		return false
	}
	switch p.Schedule {
	case "daily":
		return now.Sub(p.LastRun) >= 24*time.Hour
	case "weekly":
		return now.Sub(p.LastRun) >= 7*24*time.Hour
	}
	return false
}
