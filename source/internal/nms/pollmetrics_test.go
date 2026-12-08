package nms

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"indir/device"
)

// Every poll is kept with how it went, the failed ones too; the rates and charts see only samples with readings.
func TestPollMetrics(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	d := device.Device{Name: "rtr", Platform: "eos", Address: "10.0.0.9"}
	var members []Member
	n := &fakeNet{now: clk.now, gi2Up: map[string]bool{}, probeBad: map[string]bool{}, dead: map[string]bool{}, fanState: map[string]string{}, serial: map[string]string{}, opens: map[string]int{}}
	s := testService(t, "n1", n, clk, []device.Device{d}, &members)
	down := false
	s.open = func(device.Device, device.Credential) (device.Driver, error) {
		if down {
			return nil, errors.New("no route to host")
		}
		return routeDrv{&atomic.Int32{}, &atomic.Int32{}}, nil
	}
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	first := s.Store.LoadSnapshot("rtr")
	if first.Reads["login"].At != first.At || first.Reads["facts"].At != first.At {
		t.Fatalf("reads %+v", first.Reads)
	}
	down = true
	clk.t = clk.t.Add(time.Minute)
	s.pollOne(context.Background(), d, device.Credential{}, time.Minute, time.Hour)
	sn := s.Store.LoadSnapshot("rtr")
	if sn.Reads["login"].At != sn.At || sn.Reads["facts"].At != first.At { // a read not run keeps what it had
		t.Fatalf("reads %+v", sn.Reads)
	}
	smp := s.Store.Samples("rtr", 0, clk.t.Unix()+1)
	if len(smp) != 2 || smp[1].Poll == nil || smp[1].Poll.OK != 0 || smp[1].hasData() {
		t.Fatalf("samples %+v", smp)
	}
	for _, x := range DataOnly(smp) {
		if x.T == sn.At {
			t.Error("a failed poll is among the readings")
		}
	}
	st := StatsOfPolls(smp)
	if st.Polls != 2 || st.Failed != 1 {
		t.Errorf("%+v", st)
	}
	ser := PollSeries(smp)
	if len(ser.T) != 2 || *ser.Values["answered"][0] != 100 || *ser.Values["answered"][1] != 0 {
		t.Errorf("%+v", ser)
	}
}

func TestPollStatsPercentile(t *testing.T) {
	var smp []Sample
	for i := 1; i <= 100; i++ {
		smp = append(smp, Sample{Poll: &PollSample{MS: int64(i), OK: 2}})
	}
	if st := StatsOfPolls(smp); st.P95MS != 95 || st.MaxMS != 100 || st.AvgMS != 50 {
		t.Errorf("%+v", st)
	}
}
