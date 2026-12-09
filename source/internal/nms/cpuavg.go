package nms

import (
	"math"

	"indir/device"
)

// cpuTau is how long the average of the CPU readings remembers: about three minutes.
const cpuTau = 180.0

// smoothCPU keeps a running average of a device that gives only its newest CPU reading (Aruba CX, Junos, FortiOS ...), which
// swings between nearly nothing and a full CPU from one poll to the next.  prev is the average at the poll before, at prevAt.
func smoothCPU(c *device.CPU, prev float64, prevAt, now int64) {
	if c == nil || c.OneMin > 0 {
		return
	}
	dt := float64(now - prevAt)
	if prevAt == 0 || dt <= 0 || dt > 900 {
		c.Avg = c.Now
		return
	}
	a := 1 - math.Exp(-dt/cpuTau)
	c.Avg = prev + a*(c.Now-prev)
}
