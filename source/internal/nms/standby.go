package nms

// The passive unit of a high-availability pair does not bring its BGP and OSPF sessions up: that is how it should be, so they
// are neither alerted nor reported while it is passive.  For a few minutes after it takes over they are read at every poll and
// given the time to come up.
const takeOverGrace = 3 * 60

// standby says that this unit is the passive one.
func (sn *Snapshot) standby() bool { return sn.Resources != nil && sn.Resources.HA == "passive" }

// peersQuiet says that the routing sessions are not to be judged.
func (sn *Snapshot) peersQuiet() bool {
	return sn.standby() || (sn.TookOver > 0 && sn.At-sn.TookOver < takeOverGrace)
}
