package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"indir/internal/core"
)

func TestRequestsAreTimedWithTheirSteps(t *testing.T) {
	w := &WebServer{}
	h := w.authedCT(func(rw http.ResponseWriter, r *http.Request, s *Session) {
		t0 := time.Now()
		time.Sleep(20 * time.Millisecond)
		core.TraceFrom(r.Context()).Step(t0, "a step")
		rw.WriteHeader(http.StatusTeapot)
	}, false)
	r := httptest.NewRequest("GET", "/api/nms/device?name=sw1&secret=abc", nil)
	r = r.WithContext(contextWithProxySession(r))
	h(httptest.NewRecorder(), r)
	all := core.RequestTimes()
	last := all[len(all)-1]
	if last.Path != "/api/nms/device?name=sw1&secret" || last.Status != http.StatusTeapot || last.Ms < 20 || !last.Relayed {
		t.Fatalf("recorded %+v", last)
	}
	if len(last.Steps) != 1 || last.Steps[0].Name != "a step" || last.Steps[0].Took < 20 {
		t.Fatalf("steps %+v", last.Steps)
	}
}

func contextWithProxySession(r *http.Request) (ctx context.Context) {
	return context.WithValue(r.Context(), ProxyCtxKey{}, &Session{User: "t"})
}
