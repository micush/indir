package main

import (
	"strings"
	"testing"
)

func TestTshootTarRoundTrip(t *testing.T) {
	in := map[string][]byte{"a/b.txt": []byte("one"), "README.txt": []byte("two"), "../evil": []byte("x")}
	tgz, err := tarFiles(in, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := untarFiles(tgz)
	if err != nil || string(out["a/b.txt"]) != "one" || string(out["README.txt"]) != "two" {
		t.Fatalf("%v %v", out, err)
	}
	if _, bad := out["../evil"]; bad || string(out["evil"]) != "x" {
		t.Fatalf("a name above the node's folder must be kept inside it: %v", out)
	}
}

func TestTshootNodeBundle(t *testing.T) {
	n := newTNode(t, "t1")
	tgz, err := n.mg.TshootNode(false, "tester")
	if err != nil {
		t.Fatal(err)
	}
	files, err := untarFiles(tgz)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"README.txt", "indir/config.json", "indir/cluster.json", "system/system.txt", "net/ip-addr.txt", "indir/virtual-mac-tests.json", "indir/goroutines.txt", "indir/memory.txt"} {
		if _, ok := files[want]; !ok {
			t.Errorf("%s is missing; have %d files", want, len(files))
		}
	}
	if g := string(files["indir/goroutines.txt"]); !strings.Contains(g, "goroutine ") || !strings.Contains(g, "TestTshootNodeBundle") {
		t.Fatalf("the goroutine dump is missing or empty: %.200s", g)
	}
	for _, want := range []string{"Go runtime, as found", "after a collection", "heap in use", "soft limit", "VmRSS", "what holds the heap"} {
		if m := string(files["indir/memory.txt"]); !strings.Contains(m, want) {
			t.Errorf("the memory report lacks %q: %.400s", want, m)
		}
	}
	if c := string(files["indir/config.json"]); strings.Contains(c, `"key": "dgw"`) {
		t.Errorf("the gateway key is in the bundle: %s", c)
	}
	if !strings.Contains(string(files["README.txt"]), "secrets were removed") {
		t.Error("the README does not say what was removed")
	}
	// the same through the op (what the CLI calls)
	if _, err := n.mg.Op("tshoot.node", nil, "tester"); err != nil {
		t.Fatal(err)
	}
}

// Two clustered nodes: one bundle with a folder per node, and a node that cannot be reached has a note, not a failure.
func TestTshootClusterBundle(t *testing.T) {
	a, b := twoNodeCluster(t)
	withWeb(t, a)
	withWeb(t, b)
	tgz, err := a.mg.TshootCluster(false, "tester")
	if err != nil {
		t.Fatal(err)
	}
	files, err := untarFiles(tgz)
	if err != nil {
		t.Fatal(err)
	}
	var mine, theirs int
	for n := range files {
		switch {
		case strings.Contains(n, "-this-node/indir/config.json"):
			mine++
		case strings.HasSuffix(n, "/indir/config.json"):
			theirs++
		}
	}
	if mine != 1 || theirs != 1 || !strings.Contains(string(files["README.txt"]), "collected") {
		t.Fatalf("one folder per node expected: %d %d, files %d", mine, theirs, len(files))
	}
	// the other node answers 503 to the relay: noted, and this node's own bundle is still there
	b.mg.webH = nil
	tgz, err = a.mg.TshootCluster(false, "tester")
	if err != nil {
		t.Fatal(err)
	}
	files, _ = untarFiles(tgz)
	lost := false
	for n := range files {
		if strings.HasSuffix(n, "/NOT-COLLECTED.txt") {
			lost = true
		}
	}
	if !lost || !strings.Contains(string(files["README.txt"]), "NOT COLLECTED") {
		t.Fatalf("an unreachable node must be noted: %s", files["README.txt"])
	}
}

// The heap profile's text form is read into the sites that hold the most.
func TestHeapTopText(t *testing.T) {
	prof := `heap profile: 3: 3145728 [9: 9437184] @ heap/1048576
1: 2097152 [4: 8388608] @ 0x1 0x2 0x3
#	0x401000	indir/internal/nms.(*Store).load+0x1d	/src/nms/store.go:120
#	0x401100	encoding/json.Unmarshal+0x2b	/usr/lib/go/json.go:50

1: 1048576 [2: 2097152] @ 0x4
#	0x402000	main.small+0x10	/src/main.go:9

0: 0 [3: 524288] @ 0x5
#	0x403000	main.gone+0x10	/src/main.go:19

# runtime.MemStats
# Alloc = 3145728
`
	out := heapTopText(prof, 2)
	i, j := strings.Index(out, "nms.(*Store).load"), strings.Index(out, "main.small")
	if i < 0 || j < 0 || i > j || !strings.Contains(out, "2.0 MB  1 objects") || !strings.Contains(out, "store.go:120") {
		t.Fatalf("the biggest site comes first, with its frames:\n%s", out)
	}
	if !strings.Contains(out, "3 sites, 3.0 MB live in all") {
		t.Errorf("the total: %s", out)
	}
	if got := heapTop(5); !strings.Contains(got, "sites") {
		t.Errorf("the live profile: %q", got)
	}
}
