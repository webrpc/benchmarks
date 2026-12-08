// Package proccpu reads the CPU time of other processes.
package proccpu

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Total is the CPU seconds (user + system, all threads) the processes have used so far.
func Total(pids []int) float64 {
	var total float64
	for _, pid := range pids {
		v, _ := one(pid)
		total += v
	}
	return total
}

// Each is the CPU seconds of every pid that could be read, zero included; exited pids are absent.
func Each(pids []int) map[int]float64 {
	out := make(map[int]float64, len(pids))
	for _, pid := range pids {
		if v, ok := one(pid); ok {
			out[pid] = v
		}
	}
	return out
}

// Self is this process's CPU seconds so far.
func Self() float64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	d := func(t syscall.Timeval) time.Duration {
		return time.Duration(t.Sec)*time.Second + time.Duration(t.Usec)*time.Microsecond
	}
	return (d(ru.Utime) + d(ru.Stime)).Seconds()
}

func one(pid int) (float64, bool) {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			return 0, false
		}
		// comm may contain spaces; fields after the closing paren start at "state".
		s := string(b)
		f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(f) < 13 {
			return 0, false
		}
		ut, _ := strconv.ParseFloat(f[11], 64)
		st, _ := strconv.ParseFloat(f[12], 64)
		return (ut + st) / 100, true // CLK_TCK is 100 on Linux
	}
	out, err := exec.Command("ps", "-o", "cputime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, false
	}
	return ParseCPUTime(string(out)), true
}

// ParseCPUTime reads ps's [[H:]M:]S[.cc] format.
func ParseCPUTime(s string) float64 {
	var total float64
	for _, part := range strings.Split(strings.TrimSpace(s), ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0
		}
		total = total*60 + v
	}
	return total
}
