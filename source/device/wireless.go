package device

import "context"

// Wireless is what a controller knows of the access points and switches it manages: one entry per part it answered (access
// points with their radios, uptime, load and the switch port they hang from; the wireless clients; managed switches and their
// ports), in the same shape as Routing and as the device reports them.  Unavailable says why a part is missing.
type Wireless = Routing

// Wirelesser is a driver that reads its managed access points, wireless clients and managed switches.
type Wirelesser interface {
	Wireless(ctx context.Context) (Wireless, error)
}
