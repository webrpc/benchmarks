// Package prof adds opt-in -cpuprofile and -memprofile flags.
package prof

import (
	"flag"
	"log"
	"os"
	"runtime"
	"runtime/pprof"
)

// Flags holds the profile output paths; empty means off.
type Flags struct{ CPU, Mem string }

// Register adds -cpuprofile and -memprofile to the default flag set.
func Register() *Flags {
	f := &Flags{}
	flag.StringVar(&f.CPU, "cpuprofile", "", "write a CPU profile to this file")
	flag.StringVar(&f.Mem, "memprofile", "", "write an allocation profile to this file on exit")
	return f
}

// Start begins profiling and returns a stop func that flushes the files.
func (f *Flags) Start() (stop func()) {
	var cpu *os.File
	if f.CPU != "" {
		var err error
		if cpu, err = os.Create(f.CPU); err != nil {
			log.Fatal(err)
		}
		if err = pprof.StartCPUProfile(cpu); err != nil {
			log.Fatal(err)
		}
	}
	return func() {
		if cpu != nil {
			pprof.StopCPUProfile()
			cpu.Close()
		}
		if f.Mem != "" {
			m, err := os.Create(f.Mem)
			if err != nil {
				log.Print(err)
				return
			}
			defer m.Close()
			runtime.GC()
			if err := pprof.Lookup("allocs").WriteTo(m, 0); err != nil {
				log.Print(err)
			}
		}
	}
}
