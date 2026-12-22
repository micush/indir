package main

import (
	"strings"
	"testing"

	"indir/internal/nms"
)

func TestChartCopiesText(t *testing.T) {
	for want, c := range map[string]nms.CopiesStatus{
		"not checked yet": {}, "  complete: all": {At: 1, Devices: 3}, "NOT complete: another node has more of 4": {At: 1, Devices: 3, Missing: 4, Problem: "the disk is nearly full"},
		"copying: 7": {Running: true, Missing: 7}, "not every node could say": {At: 1, Devices: 3, Unasked: []string{"n2:1"}},
		"history of no device": {At: 1}, "no second copy": {At: 1, NoOthers: true}, "nms_copies is 1": {At: 1, OneCopy: true}} {
		if s := chartCopiesText(c); !strings.Contains(s, want) {
			t.Errorf("%+v: %s", c, s)
		}
	}
}
