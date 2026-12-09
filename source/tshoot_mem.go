package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
)

// memoryReport is what the troubleshooting bundle says of the memory of this process: the Go runtime's numbers before and after a
// collection (what the process holds when nothing is garbage), the limit it is held to, the process's and its cgroup's own numbers
// from the kernel, the ZFS cache when there is one, and the places that hold the most heap.  Numbers and function names only.
//
// force says whether to run a collection first: on a node that is swapping, with a heap of gigabytes, that takes minutes, so the
// bundle first takes the report without it and then, if there is time, one with it.
func memoryReport(force bool) string {
	mb := func(b uint64) string { return fmt.Sprintf("%.1f MB", float64(b)/(1<<20)) }
	var sb strings.Builder
	stats := func(title string, m *runtime.MemStats) {
		fmt.Fprintf(&sb, "# %s\n", title)
		fmt.Fprintf(&sb, "heap in use        %s  (%d objects)\n", mb(m.HeapAlloc), m.HeapObjects)
		fmt.Fprintf(&sb, "heap spans in use  %s\n", mb(m.HeapInuse))
		fmt.Fprintf(&sb, "heap idle          %s  (of which given back to the system: %s)\n", mb(m.HeapIdle), mb(m.HeapReleased))
		fmt.Fprintf(&sb, "heap from system   %s\n", mb(m.HeapSys))
		fmt.Fprintf(&sb, "stacks             %s\n", mb(m.StackInuse))
		fmt.Fprintf(&sb, "all from system    %s\n", mb(m.Sys))
		fmt.Fprintf(&sb, "next collection at %s\n", mb(m.NextGC))
		fmt.Fprintf(&sb, "collections        %d, %.2f%% of the CPU, %.1f s paused in all\n\n", m.NumGC, m.GCCPUFraction*100, float64(m.PauseTotalNs)/1e9)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	stats("Go runtime, as found", &before)
	if force {
		runtime.GC() // so that what follows is what the process holds, and the heap profile is of now
		runtime.ReadMemStats(&after)
		stats("Go runtime, after a collection (runtime.GC)", &after)
	} else {
		sb.WriteString("# (no collection was forced in this report: the heap profile below is as of the last one the runtime made)\n\n")
	}
	fmt.Fprintf(&sb, "# limits\nsoft limit (GOMEMLIMIT or indir's own) %s\nGOMEMLIMIT=%q GOGC=%q\ngoroutines %d, CPUs %d\n\n",
		func() string {
			if l := debug.SetMemoryLimit(-1); l > 1<<60 {
				return "none"
			} else {
				return mb(uint64(l))
			}
		}(), os.Getenv("GOMEMLIMIT"), os.Getenv("GOGC"), runtime.NumGoroutine(), runtime.NumCPU())

	sb.WriteString("# this process (/proc/self/status)\n")
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "Vm") || strings.HasPrefix(l, "Rss") || strings.HasPrefix(l, "Threads") {
				sb.WriteString(l + "\n")
			}
		}
	}
	if b, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		p := ""
		for _, l := range strings.Split(string(b), "\n") { // cgroup v2: the line "0::/path"
			if strings.HasPrefix(l, "0::") {
				p = strings.TrimSpace(strings.TrimPrefix(l, "0::"))
			}
		}
		if p != "" && !strings.Contains(p, "..") {
			sb.WriteString("\n# its cgroup " + p + "\n")
			for _, f := range []string{"memory.current", "memory.peak", "memory.max", "memory.swap.current"} {
				if v, err := os.ReadFile("/sys/fs/cgroup" + p + "/" + f); err == nil {
					sb.WriteString(f + " " + strings.TrimSpace(string(v)) + "\n")
				}
			}
			if v, err := os.ReadFile("/sys/fs/cgroup" + p + "/memory.stat"); err == nil {
				for _, l := range strings.Split(string(v), "\n") {
					for _, k := range []string{"anon ", "file ", "kernel ", "slab ", "sock ", "shmem "} {
						if strings.HasPrefix(l, k) {
							sb.WriteString("stat " + l + "\n")
						}
					}
				}
			}
		}
	}
	if b, err := os.ReadFile("/proc/spl/kstat/zfs/arcstats"); err == nil {
		sb.WriteString("\n# ZFS cache (arcstats; the kernel does not count it as available memory)\n")
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) == 3 && (f[0] == "size" || f[0] == "c" || f[0] == "c_min" || f[0] == "c_max" || f[0] == "hits" || f[0] == "misses") {
				n, _ := strconv.ParseUint(f[2], 10, 64)
				fmt.Fprintf(&sb, "%-6s %d  (%s)\n", f[0], n, mb(n))
			}
		}
	}
	sb.WriteString("\n# what holds the heap: the places that allocated the most of what is live, as of the collection above\n")
	sb.WriteString(heapTop(40))
	return sb.String()
}

// heapTop lists the n allocation sites that hold the most live heap, from the runtime's heap profile (a sample: the profile counts
// about one allocation in 512 KB, so small sites are missing and sizes are estimates).
func heapTop(n int) string {
	pr := pprof.Lookup("heap")
	if pr == nil {
		return "no heap profile\n"
	}
	var sb strings.Builder
	if err := pr.WriteTo(&sb, 1); err != nil {
		return err.Error() + "\n"
	}
	return heapTopText(sb.String(), n)
}

// heapTopText reads the text form of a heap profile ("N: B [N: B] @ addresses" and, under it, "#\t0x...\tfunction+0x..\tfile:line"
// per frame) and says the n sites with the most live bytes: the size, the objects, and the first frames of the stack.
func heapTopText(prof string, n int) string {
	type site struct {
		bytes, objs int64
		frames      []string
	}
	var sites []*site
	var cur *site
	var total int64
	for _, l := range strings.Split(prof, "\n") {
		switch {
		case strings.Contains(l, " @ ") && strings.Contains(l, ":") && !strings.HasPrefix(l, "#"):
			cur = nil
			f := strings.Fields(l) // "objs: bytes [aobjs: abytes] @ ..."
			if len(f) >= 2 {
				o, e1 := strconv.ParseInt(strings.TrimSuffix(f[0], ":"), 10, 64)
				b, e2 := strconv.ParseInt(strings.TrimSuffix(f[1], "]"), 10, 64)
				if e1 == nil && e2 == nil {
					cur = &site{bytes: b, objs: o}
					sites = append(sites, cur)
					total += b
				}
			}
		case cur != nil && strings.HasPrefix(l, "#\t0x"):
			p := strings.Split(l, "\t") // "#", "0x...", "function+0x..", "file:line"
			if len(p) >= 4 && len(cur.frames) < 8 {
				fn := p[2]
				if i := strings.LastIndex(fn, "+0x"); i > 0 {
					fn = fn[:i]
				}
				if !strings.HasPrefix(fn, "runtime.") { // the allocator's own frames say nothing
					cur.frames = append(cur.frames, strings.TrimSpace(fn+" "+p[3]))
				}
			}
		}
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].bytes > sites[j].bytes })
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d sites, %.1f MB live in all\n", len(sites), float64(total)/(1<<20))
	for i, s := range sites {
		if i >= n {
			break
		}
		fmt.Fprintf(&sb, "\n%8.1f MB  %d objects\n", float64(s.bytes)/(1<<20), s.objs)
		for _, f := range s.frames {
			sb.WriteString("             " + f + "\n")
		}
	}
	return sb.String()
}
