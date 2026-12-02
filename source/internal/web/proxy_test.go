package web

import (
	"testing"
)

// the flow collector is gone (v7): its routes are not relayed any more
func TestProxyRefusesFlowCalls(t *testing.T) {
	for _, p := range []string{"/api/flow/report?by=host&range=1h", "/api/flow/exporters", "/api/flow/status"} {
		if err := ProxyAllowed("GET", p); err == nil {
			t.Errorf("%s was allowed", p)
		}
	}
}

// Every page can be driven on any node: the monitoring pages included; only signing in and out, the session, SSO, the relay
// and the cluster-wide pages stay on the node the browser talks to.
func TestEveryPageRelays(t *testing.T) {
	for _, p := range []string{"/api/nms/devices", "/api/nms/device?name=switch1", "/api/nms/series?device=switch1&range=1h",
		"/api/nms/events", "/api/nms/dashboard", "/api/nms/inventory", "/api/syslog", "/api/qstats", "/api/metrics/alerts.yml",
		"/api/help", "/api/ldap/test", "/api/tshoot/node", "/api/gateways", "/api/alerts"} {
		if err := ProxyAllowed("GET", p); err != nil {
			t.Errorf("%s cannot be relayed: %v", p, err)
		}
	}
	for _, p := range []string{"/api/login", "/api/logout", "/api/session", "/api/sso/start", "/api/proxy?node=x&path=/api/gateways",
		"/api/tshoot", "/api/tshoot/download", "/api/clusterhost"} {
		if ProxyAllowed("GET", p) == nil {
			t.Errorf("%s was relayed", p)
		}
	}
}
