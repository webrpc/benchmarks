package main

import (
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/webrpc/benchmarks/internal/proccpu"
)

// proc is a child in its own process group, so one signal reaches its workers too.
type proc struct {
	name string
	cmd  *exec.Cmd
	done chan struct{}
	once sync.Once
}

func (p *proc) pid() int { return p.cmd.Process.Pid }

// start launches cmd in a new process group and tracks it until it exits.
func start(name string, cmd *exec.Cmd) (*proc, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	p := &proc{name: name, cmd: cmd, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// stop signals the whole process group, then kills it if it does not exit within 5 s.
// It runs once; an already exited process is not signaled, since its pid may be reused.
func (p *proc) stop() {
	p.once.Do(func() {
		select {
		case <-p.done:
			return
		default:
		}
		syscall.Kill(-p.pid(), syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			syscall.Kill(-p.pid(), syscall.SIGKILL)
			<-p.done
		}
	})
}

// withEnv returns base with each KEY=value set, dropping any earlier entry for the same key.
func withEnv(base []string, kv ...string) []string {
	drop := map[string]bool{}
	for _, e := range kv {
		drop[e[:strings.IndexByte(e, '=')+1]] = true
	}
	var out []string
	for _, e := range base {
		if i := strings.IndexByte(e, '='); i >= 0 && drop[e[:i+1]] {
			continue
		}
		out = append(out, e)
	}
	return append(out, kv...)
}

// descendants returns root and every process below it, from one ps snapshot.
func descendants(root int) []int {
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		return []int{root}
	}
	return tree(root, string(out))
}

// tree walks the "pid ppid" lines of ps output down from root.
func tree(root int, psOut string) []int {
	kids := map[int][]int{}
	for _, line := range strings.Split(psOut, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		kids[ppid] = append(kids[ppid], pid)
	}
	pids := []int{root}
	for i := 0; i < len(pids); i++ {
		pids = append(pids, kids[pids[i]]...)
	}
	return pids
}

// meter sums CPU over a process tree and keeps the last value seen per pid, so a worker
// that exits between samples still counts. Only servers are metered; drivers report their own.
type meter struct {
	root int
	mu   sync.Mutex
	last map[int]float64
}

func newMeter(root int) *meter { return &meter{root: root, last: map[int]float64{}} }

// sample reads the tree now and folds it into the per-pid maxima.
func (m *meter) sample() { m.merge(proccpu.Each(descendants(m.root))) }

func (m *meter) merge(cur map[int]float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for pid, v := range cur {
		if v > m.last[pid] {
			m.last[pid] = v
		}
	}
}

// total is the CPU seconds, all threads, of every pid seen so far.
func (m *meter) total() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var t float64
	for _, v := range m.last {
		t += v
	}
	return t
}

// portFree reports whether 127.0.0.1:port can be listened on right now.
func portFree(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// perfCores is the number of performance cores; half of them go to each side.
func perfCores() int {
	if out, err := exec.Command("sysctl", "-n", "hw.perflevel0.physicalcpu").Output(); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && n > 0 {
			return n
		}
	}
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	return n
}
