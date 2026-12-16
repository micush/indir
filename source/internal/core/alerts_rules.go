package core

// The rules of the alerts (see alerts.go) and what they read.

var AlertDefs = []alertDef{
	{ID: "listener_down", Title: "MCP listener down", Subject: "gateway", Kind: "updown", Sev: "critical", On: true, Go: "gateways"},
	{ID: "gateway_down", Title: "Gateway down or cut off", Subject: "gateway", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 1, Go: "gateways"},
	{ID: "no_active_gateway", Title: "No active gateway", Subject: "gateway", Kind: "updown", Sev: "critical", On: true, Go: "gateways"},
	{ID: "certificate_expiring", Title: "Certificate about to expire", Subject: "certificate", Kind: "value", Sev: "warning", On: true, Unit: "days left", Below: true, Thresh: 14, ForMin: 0, Go: "cfg_web"},
	{ID: "backup_failed", Title: "Backup failed", Subject: "", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 30, Go: "cfg_backup"},
	{ID: "cpu_high", Title: "CPU busy", Subject: "", Kind: "value", Sev: "warning", On: true, Unit: "% CPU", Thresh: 90, ForMin: 15, Go: "host"},
	{ID: "memory_high", Title: "Memory nearly full", Subject: "", Kind: "value", Sev: "warning", On: true, Unit: "% memory", Thresh: 90, ForMin: 15, Go: "host"},
	{ID: "node_down", Title: "Cluster node not answering", Subject: "node", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 1, Go: "cluster"},
	{ID: "device_down", Title: "Device not answering", Subject: "device", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_session_down", Title: "Routing session down", Subject: "session", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 1, Go: "devices"},
	{ID: "device_bfd_down", Title: "BFD session down", Subject: "session", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 1, Go: "devices"},
	{ID: "device_partial", Title: "Device answering only in part", Subject: "device", Kind: "updown", Sev: "warning", On: true, DefMode: "in_a_row", DefAfter: 3, Go: "devices"},
	{ID: "device_interface_errors", Title: "Interface errors", Subject: "interface", Kind: "value", Sev: "warning", On: true, Unit: "errors/s", Thresh: 10, ForMin: 15, Go: "devices"},
	{ID: "device_interface_util", Title: "Interface busy", Subject: "interface", Kind: "value", Sev: "warning", On: true, Unit: "% used", Thresh: 90, ForMin: 15, Go: "devices"},
	{ID: "device_temp_high", Title: "Device temperature high", Subject: "sensor", Kind: "value", Sev: "warning", On: true, Unit: "°C", Thresh: 75, ForMin: 10, Go: "devices"},
	{ID: "device_rebooted", Title: "Device restarted", Subject: "device", Kind: "value", Sev: "info", On: true, Unit: "min since start", Below: true, Thresh: 15, ForMin: 0, Go: "devices"},
	{ID: "node_poll_late", Title: "Polling running late", Subject: "", Kind: "value", Sev: "warning", On: true, Unit: "s late", Thresh: 120, ForMin: 10, Go: "host"},
	{ID: "device_optic", Title: "Transceiver light out of range", Subject: "transceiver", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 5, Go: "devices"},
	{ID: "device_part_failed", Title: "Power supply, fan or sensor failed", Subject: "part", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_member_down", Title: "Meraki device offline", Subject: "member", Kind: "updown", Sev: "critical", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_member_alerting", Title: "Meraki device alerting", Subject: "member", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_port_closed", Title: "Port not answering", Subject: "port", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_probe_failing", Title: "SLA probe failing", Subject: "probe", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 3, Go: "devices"},
	{ID: "device_service_down", Title: "Service not running", Subject: "service", Kind: "updown", Sev: "warning", On: true, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_interface_down", Title: "Named interface down", Subject: "interface", Kind: "updown", Sev: "warning", On: false, DefMode: "minutes", DefAfter: 2, Go: "devices"},
	{ID: "device_cpu_high", Title: "Device CPU busy", Subject: "device", Kind: "value", Sev: "warning", On: true, Unit: "% CPU", Thresh: 90, ForMin: 15, Go: "devices"},
	{ID: "device_memory_high", Title: "Device memory nearly full", Subject: "device", Kind: "value", Sev: "warning", On: true, Unit: "% memory", Thresh: 90, ForMin: 15, Go: "devices"},
	{ID: "device_disk_high", Title: "Device disk nearly full", Subject: "filesystem", Kind: "value", Sev: "warning", On: true, Unit: "% full", Thresh: 90, ForMin: 10, Go: "devices"},
	{ID: "disk_full", Title: "Disk nearly full", Subject: "filesystem", Kind: "value", Sev: "warning", On: true, Unit: "% full", Thresh: 90, ForMin: 10, Go: "host"},
}

func AlertDefByID(id string) (alertDef, bool) {
	for _, d := range AlertDefs {
		if d.ID == id {
			return d, true
		}
	}
	return alertDef{}, false
}
