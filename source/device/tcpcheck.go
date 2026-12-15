package device

// The TCP ports platform (tcp): a device that is only asked whether the ports listed for it (PortChecks, the TCP tab) accept a
// connection.  No ping and no login.  All accept: ok; some: warn; none: bad.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

func init() {
	Register("tcp", func(d Device, _ Credential) (Driver, error) { return &tcpCheck{d: d}, nil })
}

// PortStatus is the status of a TCP ports device from what its ports did, with the detail that says which did not answer.
func PortStatus(res []PortResult) (status, detail string) {
	var down []string
	for _, r := range res {
		if r.State != "open" {
			down = append(down, fmt.Sprintf("%d %s", r.Port, r.State))
		}
	}
	switch {
	case len(res) == 0:
		return "bad", "no ports to test"
	case len(down) == 0:
		return "ok", "answering"
	case len(down) == len(res):
		status = "bad"
	default:
		status = "warn"
	}
	return status, fmt.Sprintf("%d of %d ports not answering: %s", len(down), len(res), strings.Join(down, ", "))
}

// tryPorts connects to every listed port at once.
func tryPorts(ctx context.Context, d Device, wait time.Duration) []PortResult {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	res := make([]PortResult, len(d.PortChecks))
	var wg sync.WaitGroup
	for i, pc := range d.PortChecks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = PortResult{Proto: pc.Proto, Port: pc.Port, State: "open"}
			conn, err := dialFn(ctx, net.JoinHostPort(d.Address, strconv.Itoa(pc.Port)))
			if err != nil {
				res[i].State = "timeout"
				if strings.Contains(err.Error(), "refused") {
					res[i].State = "closed"
				}
				return
			}
			conn.Close()
		}()
	}
	wg.Wait()
	return res
}

type tcpCheck struct{ d Device }

// Facts is a test of the device: nothing is read from it, and it fails unless every port accepts.
func (c *tcpCheck) Facts(ctx context.Context) (Facts, error) {
	if st, detail := PortStatus(tryPorts(ctx, c.d, 4*time.Second)); st != "ok" {
		return Facts{}, errors.New(detail)
	}
	return Facts{}, nil
}

func (c *tcpCheck) Interfaces(context.Context) ([]Interface, error) { return nil, ErrUnsupported }
func (c *tcpCheck) Neighbors(context.Context) ([]Neighbor, error)   { return nil, ErrUnsupported }
func (c *tcpCheck) Config(context.Context) (string, error)          { return "", ErrUnsupported }
func (c *tcpCheck) Show(context.Context, string) (string, error)    { return "", ErrUnsupported }
func (c *tcpCheck) Close(context.Context)                           {}

// RawChange refuses: there is nothing on such a device to change.
func (c *tcpCheck) RawChange(context.Context, Raw, bool) (RawResult, error) {
	return RawResult{}, errors.New("a TCP ports device has nothing to change: its ports are only connected to")
}
