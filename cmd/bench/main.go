// Command bench builds and starts every server, drives loadgen against them and writes results/<run>/.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/webrpc/benchmarks/internal/certgen"
	"github.com/webrpc/benchmarks/internal/summary"
	"github.com/webrpc/benchmarks/loadgen"
)

const (
	grpcBackendAddr = "127.0.0.1:19090"
	envoyHTTP1Addr  = "127.0.0.1:18080"
	envoyH2TLSAddr  = "127.0.0.1:18443"
	basePort        = 18100
)

var allContenders = []string{"webrpc-jsonv1", "webrpc-jsonv2", "webrpc-sonic", "rest", "grpc-gateway", "grpc-web",
	"connect-json", "connect-proto", "connect-grpcweb", "twirp-json", "twirp-proto"}

type opts struct {
	rounds                 int
	duration, warmup       time.Duration
	conns                  int
	contenders, transports string
	quick                  bool
	out                    string
}

type env struct {
	o        opts
	ctx      context.Context
	pinned   bool
	envoy    string // path or ""
	runDir   string
	rawFiles map[string]*os.File
	procs    []*exec.Cmd
}

func main() {
	var o opts
	flag.IntVar(&o.rounds, "rounds", 10, "measurement rounds per mode")
	flag.DurationVar(&o.duration, "duration", 10*time.Second, "length of each measured run")
	flag.DurationVar(&o.warmup, "warmup", 10*time.Second, "warmup per contender")
	flag.IntVar(&o.conns, "conns", 64, "virtual users (connections)")
	flag.StringVar(&o.contenders, "contenders", strings.Join(allContenders, ","), "comma-separated contenders")
	flag.StringVar(&o.transports, "transports", "http1,h2tls", "comma-separated transports")
	flag.BoolVar(&o.quick, "quick", false, "1 round x 5s, 2s warmup")
	flag.StringVar(&o.out, "out", "results", "results root directory")
	flag.Parse()
	if o.quick {
		o.rounds, o.duration, o.warmup = 1, 5*time.Second, 2*time.Second
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	e := &env{o: o, ctx: ctx, rawFiles: map[string]*os.File{}}
	err := e.run()
	e.cleanup()
	if err != nil {
		log.Printf("bench FAILED: %v", err)
		os.Exit(1)
	}
}

func (e *env) cleanup() {
	for _, p := range e.procs {
		if p.Process != nil {
			syscall.Kill(-p.Process.Pid, syscall.SIGKILL)
			p.Wait()
		}
	}
	e.procs = nil
	for _, f := range e.rawFiles {
		f.Close()
	}
}

func sh(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func goModVersion(path string) string {
	v := sh("go", "list", "-m", "-f", "{{.Version}}", path)
	if v == "" {
		return "unknown"
	}
	return v
}

func (e *env) run() error {
	transports := strings.Split(e.o.transports, ",")
	var contenders, skipped []string
	e.envoy, _ = exec.LookPath("envoy")
	for _, c := range strings.Split(e.o.contenders, ",") {
		if c == "grpc-web" && e.envoy == "" {
			log.Printf("WARNING: envoy not on PATH, skipping grpc-web")
			skipped = append(skipped, "grpc-web (envoy absent)")
			continue
		}
		contenders = append(contenders, c)
	}
	if len(contenders) == 0 {
		return fmt.Errorf("no contenders")
	}
	if _, err := exec.LookPath("taskset"); err == nil && runtime.GOOS == "linux" {
		e.pinned = true
	}

	// Build everything once.
	if err := os.MkdirAll("bin", 0o755); err != nil {
		return err
	}
	if _, err := os.Stat("certs/cert.pem"); err != nil {
		if err := os.MkdirAll("certs", 0o755); err != nil {
			return err
		}
		if err := certgen.Write("certs/cert.pem", "certs/key.pem"); err != nil {
			return err
		}
	}
	log.Print("building")
	for _, c := range []string{"webrpc-jsonv1", "webrpc-jsonv2", "webrpc-sonic", "rest", "grpc-gateway", "grpc", "connect", "twirp"} {
		if out, err := exec.Command("go", "build", "-o", "bin/"+c, "./servers/"+c).CombinedOutput(); err != nil {
			return fmt.Errorf("build %s: %v\n%s", c, err, out)
		}
	}
	if out, err := exec.Command("go", "build", "-o", "bin/loadgen", "./cmd/loadgen").CombinedOutput(); err != nil {
		return fmt.Errorf("build loadgen: %v\n%s", err, out)
	}

	webrpcVer := goModVersion("github.com/webrpc/webrpc")
	date := time.Now().Format("2006-01-02")
	e.runDir = filepath.Join(e.o.out, fmt.Sprintf("%s-%s-%s-%s", date, webrpcVer, runtime.GOOS, runtime.GOARCH))
	if err := os.MkdirAll(filepath.Join(e.runDir, "raw"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(e.runDir, "logs"), 0o755); err != nil {
		return err
	}
	log.Printf("results: %s (pinning: %v)", e.runDir, e.pinned)

	cpu := cpuModel()
	if err := e.writeMeta(webrpcVer, cpu, skipped, contenders); err != nil {
		return err
	}

	// Backend and Envoy live for the whole run.
	needBackend := false
	for _, c := range contenders {
		if c == "grpc-web" {
			needBackend = true
		}
	}
	if needBackend {
		if err := e.start("grpc", "bin/grpc", "-addr", grpcBackendAddr); err != nil {
			return err
		}
		if err := waitTCP(grpcBackendAddr); err != nil {
			return err
		}
		if err := e.startEnvoy(); err != nil {
			return err
		}
		for _, a := range []string{envoyHTTP1Addr, envoyH2TLSAddr} {
			if err := waitTCP(a); err != nil {
				return fmt.Errorf("envoy: %w (see %s/logs/envoy.log)", err, e.runDir)
			}
		}
	}

	rates := map[string]int{}
	var results []summary.Result
	for _, tp := range transports {
		res, rate, err := e.runTransport(tp, contenders)
		if err != nil {
			return err
		}
		rates[tp] = rate
		results = append(results, res...)
	}

	s := summary.Summary{
		Date: date, Machine: cpu, Arch: runtime.GOOS + "/" + runtime.GOARCH,
		Rounds: e.o.rounds, DurationS: e.o.duration.Seconds(), Conns: e.o.conns,
		Rate: rates, Skipped: skipped, Results: results,
	}
	s.Charts = buildCharts(s)
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(filepath.Join(e.runDir, "summary.json"), b, 0o644); err != nil {
		return err
	}
	for _, r := range results {
		for name, st := range map[string]summary.Stat{"max_rps": r.MaxRPS, "p99_ms": r.P99ms} {
			if st.Flagged {
				log.Printf("WARNING: spread %.0f%% on %s %s %s", st.Spread*100, r.Contender, r.Transport, name)
			}
		}
	}
	log.Printf("done: %s", filepath.Join(e.runDir, "summary.json"))
	return nil
}

// serverOf names the binary that answers contender c; Connect and Twirp contenders share one server each.
func serverOf(c string) string {
	switch {
	case strings.HasPrefix(c, "connect-"):
		return "connect"
	case strings.HasPrefix(c, "twirp-"):
		return "twirp"
	}
	return c
}

// addr is where loadgen dials contender c; addrs maps each started server to its address.
func (e *env) addr(c, tp string, addrs map[string]string) string {
	if c == "grpc-web" {
		if tp == loadgen.H2TLS {
			return envoyH2TLSAddr
		}
		return envoyHTTP1Addr
	}
	return addrs[serverOf(c)]
}

func (e *env) runTransport(tp string, contenders []string) ([]summary.Result, int, error) {
	log.Printf("== transport %s: starting servers", tp)
	addrs := map[string]string{}
	var servers []*exec.Cmd
	for _, c := range contenders {
		if c == "grpc-web" {
			continue
		}
		s := serverOf(c)
		if _, ok := addrs[s]; ok {
			continue
		}
		a := "127.0.0.1:" + strconv.Itoa(basePort+len(addrs))
		addrs[s] = a
		if err := e.start(s+"-"+tp, "bin/"+s, "-addr", a, "-transport", tp); err != nil {
			return nil, 0, err
		}
		servers = append(servers, e.procs[len(e.procs)-1])
		if err := waitTCP(a); err != nil {
			return nil, 0, fmt.Errorf("%s: %w (see %s/logs)", s, err, e.runDir)
		}
	}
	defer func() {
		for _, p := range servers {
			syscall.Kill(-p.Process.Pid, syscall.SIGKILL)
			p.Wait()
		}
		e.procs = e.procs[:len(e.procs)-len(servers)]
	}()

	lg := func(c string, mode string, d time.Duration, rate int) (loadgen.Result, error) {
		args := []string{"-target", c, "-transport", tp, "-mode", mode, "-addr", e.addr(c, tp, addrs),
			"-duration", d.String(), "-conns", strconv.Itoa(e.o.conns)}
		if rate > 0 {
			args = append(args, "-rate", strconv.Itoa(rate))
		}
		name, full := "bin/loadgen", args
		if e.pinned {
			name, full = "taskset", append([]string{"-c", "2,3", "bin/loadgen"}, args...)
		}
		cmd := exec.CommandContext(e.ctx, name, full...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var r loadgen.Result
		if jerr := json.Unmarshal(out, &r); jerr != nil && err == nil {
			err = fmt.Errorf("bad loadgen output %q: %v", out, jerr)
		}
		if err != nil {
			return r, fmt.Errorf("loadgen %s %s %s failed: %v %s", c, tp, mode, err, stderr.String())
		}
		return r, nil
	}
	save := func(phase string, round int, r loadgen.Result) error {
		r.Phase, r.Round = phase, round
		b, _ := json.Marshal(r)
		f := e.rawFiles[phase+tp]
		if f == nil {
			var err error
			f, err = os.Create(filepath.Join(e.runDir, "raw", phase+"-"+tp+".jsonl"))
			if err != nil {
				return err
			}
			e.rawFiles[phase+tp] = f
		}
		_, err := fmt.Fprintf(f, "%s\n", b)
		return err
	}

	log.Printf("warmup %s", e.o.warmup)
	for _, c := range contenders {
		if _, err := lg(c, "max", e.o.warmup, 0); err != nil {
			return nil, 0, err
		}
	}

	maxRPS := map[string][]float64{}
	for r := 1; r <= e.o.rounds; r++ {
		for _, c := range contenders {
			log.Printf("%s max round %d/%d %s", tp, r, e.o.rounds, c)
			res, err := lg(c, "max", e.o.duration, 0)
			if err != nil {
				return nil, 0, err
			}
			maxRPS[c] = append(maxRPS[c], res.RPS)
			if err := save("max", r, res); err != nil {
				return nil, 0, err
			}
		}
	}
	var medians []float64
	for _, c := range contenders {
		medians = append(medians, summary.Median(maxRPS[c]))
	}
	rate := summary.RateFor(medians)
	log.Printf("%s rate = %d req/s (50%% of lowest median max)", tp, rate)

	p50, p90, p99 := map[string][]float64{}, map[string][]float64{}, map[string][]float64{}
	for r := 1; r <= e.o.rounds; r++ {
		for _, c := range contenders {
			log.Printf("%s rate round %d/%d %s", tp, r, e.o.rounds, c)
			res, err := lg(c, "rate", e.o.duration, rate)
			if err != nil {
				return nil, 0, err
			}
			p50[c] = append(p50[c], res.P50ms)
			p90[c] = append(p90[c], res.P90ms)
			p99[c] = append(p99[c], res.P99ms)
			if err := save("rate", r, res); err != nil {
				return nil, 0, err
			}
		}
	}

	var out []summary.Result
	for _, c := range contenders {
		sz, err := lg(c, "size", 0, 0)
		if err != nil {
			return nil, 0, err
		}
		if err := save("size", 1, sz); err != nil {
			return nil, 0, err
		}
		out = append(out, summary.Result{
			Contender: c, Transport: tp,
			MaxRPS: summary.NewStat(maxRPS[c]), P50ms: summary.NewStat(p50[c]),
			P90ms: summary.NewStat(p90[c]), P99ms: summary.NewStat(p99[c]),
			ReqBytes: sz.ReqBytes, RespBytes: sz.RespBytes, GzipBytes: sz.GzipBytes,
		})
	}
	return out, rate, nil
}

func (e *env) start(name, bin string, args ...string) error {
	env := os.Environ()
	full := append([]string{bin}, args...)
	if e.pinned {
		full = append([]string{"taskset", "-c", "0,1"}, full...)
		env = append(env, "GOMAXPROCS=2")
	}
	return e.spawn(name, full, env)
}

func (e *env) startEnvoy() error {
	args := []string{e.envoy, "-c", "envoy/envoy.yaml", "--concurrency", "2", "--log-level", "warn"}
	if e.pinned {
		args = append([]string{"taskset", "-c", "0,1"}, args...)
	}
	return e.spawn("envoy", args, os.Environ())
}

func (e *env) spawn(name string, args, env []string) error {
	logf, err := os.Create(filepath.Join(e.runDir, "logs", name+".log"))
	if err != nil {
		return err
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", name, err)
	}
	e.procs = append(e.procs, cmd)
	return nil
}

func waitTCP(addr string) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			c.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("%s not ready after 20s", addr)
}

func cpuModel() string {
	switch runtime.GOOS {
	case "darwin":
		return sh("sysctl", "-n", "machdep.cpu.brand_string")
	case "linux":
		if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
					return strings.TrimSpace(v)
				}
			}
		}
		for _, l := range strings.Split(sh("lscpu"), "\n") {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "Model name" {
				return strings.TrimSpace(v)
			}
		}
	}
	return "unknown"
}

func (e *env) writeMeta(webrpcVer, cpu string, skipped, contenders []string) error {
	osName := sh("uname", "-sr")
	if runtime.GOOS == "darwin" {
		osName = "macOS " + sh("sw_vers", "-productVersion") + " (" + sh("uname", "-sr") + ")"
	}
	envoyVer := "absent"
	if e.envoy != "" {
		envoyVer = sh(e.envoy, "--version")
	}
	runner := os.Getenv("ImageOS")
	if v := os.Getenv("ImageVersion"); runner != "" && v != "" {
		runner += " " + v
	}
	if runner == "" {
		runner = "local"
	}
	sha := sh("git", "rev-parse", "HEAD")
	if sh("git", "status", "--porcelain") != "" {
		sha += "-dirty"
	}
	deps := map[string]string{}
	for _, m := range []string{
		"github.com/webrpc/webrpc", "github.com/bytedance/sonic", "google.golang.org/grpc",
		"github.com/grpc-ecosystem/grpc-gateway/v2", "google.golang.org/protobuf",
		"connectrpc.com/connect/v2", "github.com/twitchtv/twirp", "github.com/HdrHistogram/hdrhistogram-go",
	} {
		deps[m] = goModVersion(m)
	}
	meta := map[string]any{
		"runner": runner, "cpu_model": cpu, "cores": runtime.NumCPU(),
		"os": osName, "goos": runtime.GOOS, "goarch": runtime.GOARCH,
		"go_version": runtime.Version(), "envoy_version": envoyVer,
		"webrpc_gen_version": webrpcVer, "dependencies": deps, "git_sha": sha,
		"pinning": e.pinned, "skipped": skipped, "contenders": contenders,
		"rounds": e.o.rounds, "duration_s": e.o.duration.Seconds(),
		"warmup_s": e.o.warmup.Seconds(), "conns": e.o.conns, "quick": e.o.quick,
		"started": time.Now().UTC().Format(time.RFC3339),
	}
	if !e.pinned {
		meta["pinning_note"] = "no taskset (or not Linux): servers and loadgen share all cores"
	}
	b, _ := json.MarshalIndent(meta, "", "  ")
	return os.WriteFile(filepath.Join(e.runDir, "meta.json"), b, 0o644)
}
