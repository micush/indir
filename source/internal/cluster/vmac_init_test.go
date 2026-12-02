package cluster

import (
	"indir/internal/core"
)

func init() { core.VmacAutoOff.Store(true) }
