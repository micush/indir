package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A read-only account can ask neither for a port change nor for a restart: both are POSTs, which the one gate refuses.
func TestPortChangeAndRebootAreRefusedToReadOnly(t *testing.T) {
	for _, p := range []string{"/api/nms/portchange", "/api/nms/portvlan", "/api/nms/peeradmin", "/api/nms/reboot"} {
		if !readOnlyDenied(httptest.NewRequest(http.MethodPost, p, nil)) {
			t.Errorf("%s is open to a read-only account", p)
		}
	}
}
