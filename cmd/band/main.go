// Command band is the whole factory in one binary: the ledger, the API and
// console server, the rehearsal swarm, the agent protocol CLI and the guard.
//
// Every agent-facing command prints a JSON envelope. Exit 0 = done,
// 2 = a factory rule refused it (read error.message, do not retry around it),
// 1 = a real failure.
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
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/victrvondoom/band-dark-factory/internal/attest"
	"github.com/victrvondoom/band-dark-factory/internal/config"
	"github.com/victrvondoom/band-dark-factory/internal/engine"
	"github.com/victrvondoom/band-dark-factory/internal/guard"
	"github.com/victrvondoom/band-dark-factory/internal/ledger"
	"github.com/victrvondoom/band-dark-factory/internal/server"
	"github.com/victrvondoom/band-dark-factory/internal/service"
	"github.com/victrvondoom/band-dark-factory/internal/sim"
)

var version = "0.1.0-dev"

const usage = `band — a lights-out software factory run by a band of agents.

  band serve [--sim] [--addr 127.0.0.1:2263]   API, live stream and console (--sim: rehearsal swarm)
  band demo [--hours 48] [--seed 7]             offline rehearsal; prints what the factory did
  band init                                     write .band/factory.yaml from the rehearsal example
  band tick                                     run the factory clock once (cron or autopilot)
  band verify                                   replay the hash chain

Agents (JSON out; exit 0 ok, 2 refused, 1 failed):
  band claim --agent ID --role builder|inspector|architect
  band heartbeat WO --agent ID --lease L
  band plan WO --agent ID --lease L --paths a/,b/x.go --est 2 [--kind feature]
  band submit WO --agent ID --lease L --sha S --paths p1,p2 --added N --removed N --tests-run N --tests-passed N --evidence H [--summary T] [--diff-file F]
  band inspect WO --agent ID --lease L --verdict pass|fail --run N --passed N [--finding T]...
  band ship WO --agent ID --sha S
  band status WO | band why WO

Operators:
  band intake --title T [--spec S] [--kind K] [--priority 0-3] [--paths ..] [--est H]
  band approve WO --by NAME | band changes WO --by NAME --note T | band andon WO --reason T | band resume WO
  band halt --reason T | band run-factory | band lights 0-4 | band regression WO --note T
  band guard            (in GitHub Actions; needs BAND_ATTEST_KEY)
  band attest verify TOKEN

Env: BAND_DB (ledger path), BAND_OPERATOR_TOKEN, BAND_AGENT_TOKEN, BAND_ATTEST_KEY.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(1)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "demo":
		err = demo(args)
	case "init":
		err = initCmd()
	case "guard":
		os.Exit(guardCmd())
	case "attest":
		os.Exit(attestCmd(args))
	case "version", "--version":
		fmt.Println("band", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		os.Exit(agentCmd(cmd, args))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "band:", err)
		os.Exit(1)
	}
}

// ---------- ledger & config resolution ----------

func dbPath(rehearsal bool) string {
	if p := os.Getenv("BAND_DB"); p != "" {
		return p
	}
	if rehearsal {
		return filepath.Join(".band", "rehearsal.sqlite")
	}
	return filepath.Join(".band", "ledger.sqlite")
}

func openLive() (*service.Service, *config.Config, func(), error) {
	cfg, err := config.Load(".")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w (run `band init` to create .band/factory.yaml)", err)
	}
	l, err := ledger.Open(dbPath(false))
	if err != nil {
		return nil, nil, nil, err
	}
	s := service.New(l, nil, "live")
	if _, err := s.Init(cfg); err != nil {
		l.Close()
		return nil, nil, nil, err
	}
	return s, cfg, func() { l.Close() }, nil
}

// ---------- serve ----------

type simLoop struct {
	mu   sync.Mutex
	m    *sim.Sim
	stop chan struct{}
}

func (s *simLoop) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"enabled": true, "running": s.m.Running, "speed": s.m.Speed, "seed": s.m.Seed()}
}

func (s *simLoop) Set(running *bool, speed *float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if speed != nil {
		if *speed < 1 || *speed > 3600 {
			return errors.New("speed must be 1..3600 factory seconds per second")
		}
		s.m.Speed = *speed
	}
	if running != nil {
		s.m.Running = *running
	}
	return nil
}

func (s *simLoop) run(ctx context.Context) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.mu.Lock()
			running, speed := s.m.Running, s.m.Speed
			s.mu.Unlock()
			if !running {
				continue
			}
			if err := s.m.Step(time.Duration(speed * 0.25 * float64(time.Second))); err != nil {
				fmt.Fprintln(os.Stderr, "band: rehearsal step:", err)
			}
		}
	}
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:2263", "listen address")
	rehearsal := fs.Bool("sim", false, "run the rehearsal swarm on a virtual clock")
	seed := fs.Uint64("seed", 7, "rehearsal seed")
	speed := fs.Float64("speed", 180, "rehearsal factory seconds per real second")
	fresh := fs.Bool("fresh", false, "rehearsal: start from an empty ledger")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var s *service.Service
	var loop *simLoop
	if *rehearsal {
		path := dbPath(true)
		if *fresh {
			for _, suf := range []string{"", "-wal", "-shm"} {
				_ = os.Remove(path + suf)
			}
		}
		l, err := ledger.Open(path)
		if err != nil {
			return err
		}
		defer l.Close()
		cfg := config.Rehearsal()
		start := time.Now().UTC().Truncate(time.Minute)
		if v, err := lastEventTime(l); err == nil && !v.IsZero() {
			start = v // resume the virtual clock where the rehearsal left off
		}
		clock := sim.NewClock(start)
		s = service.New(l, clock.Now, "rehearsal")
		if _, err := s.Init(cfg); err != nil {
			return err
		}
		m := sim.New(s, clock, cfg, *seed)
		m.Speed = *speed
		if st, _ := s.Status(); len(st.Counts) == 0 {
			m.Backlog(14)
		}
		loop = &simLoop{m: m}
		service.ClockInfo = func() (float64, bool) { st := loop.Status(); return st["speed"].(float64), st["running"].(bool) }
		go loop.run(ctx)
	} else {
		var closeFn func()
		var err error
		s, _, closeFn, err = openLive()
		if err != nil {
			return err
		}
		defer closeFn()
		go func() { // the factory clock: leases, soak, dispatch
			t := time.NewTicker(10 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if _, err := s.Tick(); err != nil {
						fmt.Fprintln(os.Stderr, "band: tick:", err)
					}
				}
			}
		}()
	}

	sv := server.New(s)
	sv.OperatorToken, sv.AgentToken, sv.Version = os.Getenv("BAND_OPERATOR_TOKEN"), os.Getenv("BAND_AGENT_TOKEN"), version
	if loop != nil {
		sv.Sim = loop
	}
	host, _, _ := net.SplitHostPort(*addr)
	if ip := net.ParseIP(host); (ip == nil || !ip.IsLoopback()) && host != "localhost" && sv.OperatorToken == "" {
		return errors.New("refusing to listen beyond loopback without BAND_OPERATOR_TOKEN")
	}
	go sv.Tail(ctx)
	hs := &http.Server{Addr: *addr, Handler: sv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sh, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		_ = hs.Shutdown(sh)
	}()
	mode := "live"
	if *rehearsal {
		mode = "rehearsal (simulated swarm)"
	}
	fmt.Printf("band %s · %s · http://%s\n", version, mode, *addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func lastEventTime(l *ledger.Ledger) (time.Time, error) {
	var t time.Time
	err := l.Tx(context.Background(), func(tx *ledger.Tx) error {
		evs, err := tx.Events(ledger.EventFilter{Limit: 1, Newest: true})
		if err == nil && len(evs) > 0 {
			t = evs[0].At.Time
		}
		return err
	})
	return t, err
}

// ---------- demo ----------

func demo(args []string) error {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	hours := fs.Int("hours", 48, "factory hours to run")
	seed := fs.Uint64("seed", 7, "seed")
	_ = fs.Parse(args)
	l, err := ledger.Open(":memory:")
	if err != nil {
		return err
	}
	defer l.Close()
	clock := sim.NewClock(time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))
	s := service.New(l, clock.Now, "rehearsal")
	cfg := config.Rehearsal()
	if _, err := s.Init(cfg); err != nil {
		return err
	}
	m := sim.New(s, clock, cfg, *seed)
	for i := 0; i < *hours*12; i++ {
		if err := m.Step(5 * time.Minute); err != nil {
			return err
		}
	}
	met, err := s.Metrics(time.Duration(*hours)*time.Hour, 6*time.Hour)
	if err != nil {
		return err
	}
	zs, _ := s.Zones()
	chain, _ := s.Verify()
	fmt.Printf("%s — %d factory hours, seed %d\n\n", cfg.Name, *hours, *seed)
	fmt.Printf("shipped %d · first-pass yield %.0f%% · shipped lights-out %.0f%% · andons %d · escapes %d\n",
		met.Shipped, met.FPY*100, met.DarknessIndex*100, met.Andons, met.Escapes)
	fmt.Printf("human minutes %.0f vs %.0f fully reviewed (estimate) · chain: %s\n\n", met.HumanMinutes, met.BaselineMinutes, chain.Detail)
	fmt.Println("zone        ceiling   now")
	for _, z := range zs {
		fmt.Printf("%-11s %-9s %s (best: %s)\n", z.ID, engine.DarknessNames[z.Ceiling], engine.DarknessNames[z.Achievable], z.BestAgent)
	}
	return nil
}

func initCmd() error {
	p := filepath.Join(".band", "factory.yaml")
	if _, err := os.Stat(p); err == nil {
		return fmt.Errorf("%s already exists", p)
	}
	if err := os.MkdirAll(".band", 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, config.RehearsalYAML(), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s — edit the zones' paths and the band, then run `band serve`\n", p)
	return nil
}

// ---------- agent & operator commands ----------

type flags struct {
	m     map[string][]string
	pos   []string
	bools map[string]bool
}

func parse(args []string) flags {
	f := flags{m: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			k := strings.TrimPrefix(a, "--")
			if kv := strings.SplitN(k, "=", 2); len(kv) == 2 {
				f.m[kv[0]] = append(f.m[kv[0]], kv[1])
				continue
			}
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				f.m[k] = append(f.m[k], args[i+1])
				i++
			} else {
				f.bools[k] = true
			}
			continue
		}
		f.pos = append(f.pos, a)
	}
	return f
}

func (f flags) s(k string) string {
	if v := f.m[k]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}
func (f flags) i(k string) int      { n, _ := strconv.Atoi(f.s(k)); return n }
func (f flags) fl(k string) float64 { n, _ := strconv.ParseFloat(f.s(k), 64); return n }
func (f flags) list(k string) []string {
	var out []string
	for _, v := range f.m[k] {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}
func (f flags) wo() int {
	if len(f.pos) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(f.pos[0]), "WO-"))
	return n
}

func agentCmd(cmd string, args []string) int {
	s, _, closeFn, err := openLive()
	if err != nil {
		return emit(nil, err)
	}
	defer closeFn()
	f := parse(args)
	var res *service.Result
	switch cmd {
	case "claim":
		res, err = s.Claim(f.s("agent"), engine.Role(f.s("role")))
	case "heartbeat":
		res, err = s.Heartbeat(f.s("agent"), f.wo(), f.s("lease"))
	case "plan":
		res, err = s.Plan(f.s("agent"), f.wo(), f.s("lease"), f.list("paths"), f.fl("est"), f.s("kind"))
	case "submit":
		sub := service.Submission{LeaseID: f.s("lease"), SHA: f.s("sha"), Branch: f.s("branch"), PRURL: f.s("pr"),
			TouchedPaths: f.list("paths"), LinesAdded: f.i("added"), LinesRemoved: f.i("removed"),
			TestsRun: f.i("tests-run"), TestsPassed: f.i("tests-passed"), EvidenceHash: f.s("evidence"), Summary: f.s("summary")}
		if p := f.s("diff-file"); p != "" {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return emit(nil, rerr)
			}
			sub.DiffExcerpt = string(b)
		}
		res, err = s.Submit(f.s("agent"), f.wo(), sub)
	case "inspect":
		res, err = s.Inspect(f.s("agent"), f.wo(), service.InspectionIn{LeaseID: f.s("lease"), Verdict: f.s("verdict"),
			ScenariosRun: f.i("run"), ScenariosPassed: f.i("passed"), Findings: f.m["finding"]})
	case "ship":
		res, err = s.Ship(f.s("agent"), f.wo(), f.s("sha"), f.s("pr"))
	case "intake":
		res, err = s.Intake(service.NewOrder{Title: f.s("title"), Spec: f.s("spec"), Kind: f.s("kind"), Priority: defInt(f, "priority", 2),
			Paths: f.list("paths"), EstHours: f.fl("est"), Source: f.s("source"), SourceURL: f.s("url"), By: f.s("by")})
	case "approve":
		res, err = s.Approve(f.wo(), f.s("by"))
	case "changes":
		res, err = s.RequestChanges(f.wo(), f.s("by"), f.s("note"))
	case "andon":
		res, err = s.PullAndon(f.wo(), f.s("by"), f.s("reason"))
	case "resume":
		res, err = s.Resume(f.wo(), f.s("by"))
	case "cancel":
		res, err = s.Cancel(f.wo(), f.s("by"), f.s("reason"))
	case "regression":
		res, err = s.ReportRegression(f.wo(), f.s("by"), f.s("note"))
	case "halt":
		res, err = s.Halt(f.s("by"), f.s("reason"))
	case "run-factory":
		res, err = s.ResumeFactory(f.s("by"))
	case "lights":
		n, perr := strconv.Atoi(firstPos(f))
		if perr != nil {
			return emit(nil, &service.RuleError{Code: "bad_input", Message: "usage: band lights 0-4"})
		}
		res, err = s.Lights(f.s("by"), n)
	case "tick":
		res, err = s.Tick()
	case "verify":
		r, verr := s.Verify()
		if verr != nil {
			return emit(nil, verr)
		}
		_ = json.NewEncoder(os.Stdout).Encode(r)
		if !r.OK {
			return 2
		}
		return 0
	case "status", "why":
		d, derr := s.Detail(f.wo())
		if derr != nil {
			return emit(nil, derr)
		}
		res = &service.Result{OK: true, Action: cmd, Order: &d.Order, Messages: []service.Message{}, AgentTasks: []string{}, Data: d}
	default:
		fmt.Fprintf(os.Stderr, "band: unknown command %q\n\n%s", cmd, usage)
		return 1
	}
	return emit(res, err)
}

func defInt(f flags, k string, def int) int {
	if f.s(k) == "" {
		return def
	}
	return f.i(k)
}

func firstPos(f flags) string {
	if len(f.pos) > 0 {
		return f.pos[0]
	}
	return ""
}

func emit(res *service.Result, err error) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err != nil {
		if re, ok := service.IsRule(err); ok {
			_ = enc.Encode(map[string]any{"ok": false, "messages": []any{}, "error": re})
			return 2
		}
		_ = enc.Encode(map[string]any{"ok": false, "messages": []any{}, "error": map[string]string{"code": "failure", "message": err.Error()}})
		return 1
	}
	_ = enc.Encode(res)
	return 0
}

// ---------- guard ----------

func guardCmd() int {
	key := os.Getenv("BAND_ATTEST_KEY")
	if len(key) < 16 {
		fmt.Fprintln(os.Stderr, "band guard: set BAND_ATTEST_KEY (a repository secret, at least 16 characters)")
		return 1
	}
	b, err := os.ReadFile(os.Getenv("GITHUB_EVENT_PATH"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "band guard: GITHUB_EVENT_PATH unreadable:", err)
		return 1
	}
	var ev struct {
		PullRequest struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Body   string `json:"body"`
			Head   struct {
				Ref string `json:"ref"`
				SHA string `json:"sha"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(b, &ev); err != nil || ev.PullRequest.Number == 0 {
		fmt.Fprintln(os.Stderr, "band guard: not a pull_request event")
		return 1
	}
	pr := guard.PR{Number: ev.PullRequest.Number, Title: ev.PullRequest.Title, Body: ev.PullRequest.Body,
		Branch: ev.PullRequest.Head.Ref, HeadSHA: ev.PullRequest.Head.SHA}
	if p := os.Getenv("BAND_COMMENTS_FILE"); p != "" {
		if c, err := os.ReadFile(p); err == nil {
			pr.Comments = []string{string(c)}
		}
	}
	v := guard.Evaluate([]byte(key), pr)
	sum := guard.Summary(pr, v)
	fmt.Print(sum)
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		if fh, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
			_, _ = fh.WriteString(sum)
			fh.Close()
		}
	}
	if !v.Pass {
		return 2
	}
	return 0
}

func attestCmd(args []string) int {
	if len(args) < 2 || args[0] != "verify" {
		fmt.Fprintln(os.Stderr, "usage: band attest verify TOKEN   (BAND_ATTEST_KEY, or the key in the local ledger)")
		return 1
	}
	key := []byte(os.Getenv("BAND_ATTEST_KEY"))
	if len(key) < 16 {
		l, err := ledger.Open(dbPath(false))
		if err != nil {
			return emit(nil, err)
		}
		_ = l.Tx(context.Background(), func(tx *ledger.Tx) error { k, err := tx.Meta("attest_key"); key = []byte(k); return err })
		l.Close()
	}
	p, err := attest.Verify(key, strings.TrimPrefix(args[1], attest.Prefix))
	if err != nil {
		return emit(nil, &service.RuleError{Code: "bad_attestation", Message: err.Error()})
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "payload": p})
	return 0
}
