package device

import "net/http"

// RebootRaw is the restart request of a device, built for its platform: the one request rawreboot.go recognizes as a restart, so
// the raw change layer sends it past its guards and treats the connection that ends as the device going away.  It does not save
// the configuration (Save is off): a restart brings back what the device had saved.  The second result is false for a platform
// the daemon has no restart for here.
func RebootRaw(drv Driver, platform string) (Raw, bool) {
	switch platform {
	case "iosxe":
		return Raw{Method: http.MethodPost, Path: "/restconf/operations/Cisco-IOS-XE-rpc:reload"}, true
	case "aoscx":
		if a, ok := drv.(*aoscx); ok {
			return Raw{Method: http.MethodPost, Path: a.path("/") + "boot"}, true
		}
	case "fortios":
		return Raw{Method: http.MethodPost, Path: "/api/v2/monitor/system/os/reboot"}, true
	case "bigip":
		return Raw{Method: http.MethodPost, Path: "/mgmt/tm/sys", Body: `{"command":"reboot"}`}, true
	case "panos", "panorama":
		return Raw{Method: "reboot"}, true
	case "eos", "nxos":
		return Raw{Lines: []string{"reload now"}}, true
	case "linux":
		return Raw{Lines: []string{"reboot"}}, true
	case "windows":
		return Raw{Lines: []string{"Restart-Computer -Force"}}, true
	}
	return Raw{}, false
}

var (
	rebootPlatforms   = []string{"aoscx", "bigip", "eos", "fortios", "iosxe", "linux", "nxos", "panorama", "panos", "windows"}
	shutdownPlatforms = []string{"aoscx", "bigip", "eos", "fortios", "iosxe", "junos", "linux", "nxos", "windows"}
)

func inList(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// RebootPlatforms are the platforms RebootRaw builds a restart for.
func RebootPlatforms() []string { return append([]string(nil), rebootPlatforms...) }

// CanReboot says whether the platform has a restart that RebootRaw builds.
func CanReboot(platform string) bool { return inList(rebootPlatforms, platform) }

// ShutdownPlatforms are the platforms whose driver takes a typed shutdown or no shutdown of a port (Changer).
func ShutdownPlatforms() []string { return append([]string(nil), shutdownPlatforms...) }

// CanShutdownPorts says whether the platform's driver takes a typed shutdown or no shutdown of a port.
func CanShutdownPorts(platform string) bool { return inList(shutdownPlatforms, platform) }

var descriptionPlatforms = []string{"aoscx", "bigip", "eos", "fortios", "iosxe", "junos", "linux", "nxos"}

// DescriptionPlatforms are the platforms whose driver sets and clears a port's description (Changer).
func DescriptionPlatforms() []string { return append([]string(nil), descriptionPlatforms...) }

// CanDescribePorts says whether the platform's driver sets and clears a port's description.
func CanDescribePorts(platform string) bool { return inList(descriptionPlatforms, platform) }

var clearPlatforms = []string{"eos", "iosxe", "junos", "panos"}

// ClearPlatforms are the platforms whose driver clears a port's counters (Changer).
func ClearPlatforms() []string { return append([]string(nil), clearPlatforms...) }

// CanClearCounters says whether the platform's driver clears a port's counters.
func CanClearCounters(platform string) bool { return inList(clearPlatforms, platform) }

var vlanPlatforms = []string{"aoscx", "eos", "nxos"}

// VLANPlatforms are the platforms whose driver puts an access port in another VLAN (AccessVLANer).
func VLANPlatforms() []string { return append([]string(nil), vlanPlatforms...) }

// CanSetVLAN says whether the platform's driver puts an access port in another VLAN.
func CanSetVLAN(platform string) bool { return inList(vlanPlatforms, platform) }
