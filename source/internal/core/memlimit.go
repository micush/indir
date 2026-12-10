package core

import (
	"math"
	"os"
	"runtime/debug"
)

// DefaultMemPct is the share of the machine's memory the process aims to stay under.
const DefaultMemPct = 70

// goMemLimit is the soft limit given to Go's garbage collector, in bytes: a little above capPct of the machine's memory (0 = the
// default), so the collector works harder as the process nears what the machine (or its cgroup) allows instead of letting it
// grow past that and get killed.  0 total (the memory is not known) is no limit.
func goMemLimit(total uint64, capPct int) int64 {
	if total == 0 {
		return math.MaxInt64
	}
	if capPct <= 0 {
		capPct = DefaultMemPct
	}
	p := capPct + 5
	if p > 97 {
		p = 97
	}
	return int64(total / 100 * uint64(p))
}

// MachineMemory is the machine's memory, or its cgroup's limit when that is lower (0 when neither is known).
func MachineMemory() uint64 {
	var total uint64
	if b, err := os.ReadFile(ProcMeminfo); err == nil {
		total, _, _, _ = ParseMeminfo(string(b))
	}
	if limit, _, ok := CgroupUsage(); ok && limit > 0 && (total == 0 || limit < total) {
		total = limit
	}
	return total
}

// ApplyGoMemLimit sets the limit, unless the operator set GOMEMLIMIT in the environment.
func ApplyGoMemLimit(total uint64, capPct int) {
	if os.Getenv("GOGC") == "" {
		// Go lets the heap grow to twice what is live before it collects (GOGC=100): a node with 1.8 GB live had 4.2 GB resident.  The
		// collector took 1% of the CPU, so collecting at half as much again costs little and keeps the process 1.5 times what it holds.
		debug.SetGCPercent(DefaultGCPercent)
	}
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	debug.SetMemoryLimit(goMemLimit(total, capPct))
}

// DefaultGCPercent is the garbage collector's growth before it runs again, when GOGC is not set.
const DefaultGCPercent = 50
