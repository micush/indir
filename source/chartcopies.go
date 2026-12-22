package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"indir/internal/core"
	"indir/internal/nms"
)

func showChartCopies(sock string) {
	var c nms.CopiesStatus
	if err := json.Unmarshal(core.Op(sock, "nms.copies", nil), &c); err != nil {
		core.Fatal(err)
	}
	fmt.Print(chartCopiesText(c))
}

// chartCopiesText says whether another node of the site can be rebuilt without losing chart history.
func chartCopiesText(c nms.CopiesStatus) string {
	var b strings.Builder
	at := func() string { return time.Unix(c.At, 0).Format("2006-01-02 15:04:05") }
	fmt.Fprintf(&b, "Chart history of the %d device(s) this node keeps:\n", c.Devices)
	switch {
	case c.Running:
		fmt.Fprintf(&b, "  copying: %d day(s) still to come from other nodes\n", c.Missing)
	case c.At == 0:
		b.WriteString("  not checked yet (it is a few minutes after the start)\n")
	case c.NoOthers:
		b.WriteString("  this node is not in a cluster: there is no second copy\n")
	case c.OneCopy:
		b.WriteString("  settings.nms_copies is 1: only the node that polls a device keeps its history\n")
	case c.Devices == 0:
		b.WriteString("  this node keeps the history of no device: it is on no gateway that lists devices, or that is not worked out yet\n")
	case c.Missing > 0:
		fmt.Fprintf(&b, "  NOT complete: another node has more of %d day(s) (checked %s)\n", c.Missing, at())
	case len(c.Unasked) > 0:
		fmt.Fprintf(&b, "  complete as far as is known (checked %s), but not every node could say what it has\n", at())
	default:
		fmt.Fprintf(&b, "  complete: all that the other nodes have is here too (checked %s)\n", at())
	}
	if len(c.Unasked) > 0 {
		fmt.Fprintf(&b, "  no answer from: %s (away, still counting, or on a version before v408)\n", strings.Join(c.Unasked, ", "))
	}
	if c.Copied > 0 {
		fmt.Fprintf(&b, "  copied since the start: %d day(s)\n", c.Copied)
	}
	if c.Problem != "" {
		fmt.Fprintf(&b, "  problem: %s\n", c.Problem)
	}
	return b.String()
}
