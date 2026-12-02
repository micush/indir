package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	in := map[string]any{"a": map[string]any{"key": "abc", "password": "pw", "name": "n", "list": []any{map[string]any{"secret": "s", "key": ""}}}}
	out := redactSecrets(in)
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "abc") || strings.Contains(string(b), `"pw"`) || !strings.Contains(string(b), `"name":"n"`) || !strings.Contains(string(b), `"secret":"(hidden)"`) {
		t.Fatalf("redacted: %s", b)
	}
	if in["a"].(map[string]any)["key"] != "abc" {
		t.Fatal("the input was changed")
	}
}

// Configurations hold what the network keeps secret: all three Configs routes refuse a read-only session, whatever the poller is doing.
func TestConfigsRefuseReadOnly(t *testing.T) {
	w := &WebServer{}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, *Session){
		"configs": w.handleNMSConfigs, "diff": w.handleNMSConfigDiff, "text": w.handleNMSConfigText} {
		for _, ro := range []bool{true} {
			rec := httptest.NewRecorder()
			h(rec, httptest.NewRequest("GET", "/api/nms/configs?device=x", nil), &Session{ReadOnly: ro})
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: read-only got %d, want 403", name, rec.Code)
			}
		}
	}
}
