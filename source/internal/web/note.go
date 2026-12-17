package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"indir/internal/core"
)

// A page of the GUI draws no warning or error between its cards: it hands them here and they go to the log (Monitor ▸ Log).
// Pages are redrawn every few seconds, so the same message from the same person is written once in ten minutes, and there
// is a limit to what one minute takes.
const (
	noteRepeat    = 10 * time.Minute
	notePerMinute = 60
	noteRunes     = 500
)

var notes struct {
	sync.Mutex
	seen   map[string]time.Time
	minute time.Time
	count  int
}

// noteAllowed says whether key is to be written now.
func noteAllowed(key string, now time.Time) bool {
	notes.Lock()
	defer notes.Unlock()
	if now.Sub(notes.minute) >= time.Minute {
		notes.minute, notes.count = now, 0
		for k, at := range notes.seen {
			if now.Sub(at) >= noteRepeat {
				delete(notes.seen, k)
			}
		}
	}
	if at, ok := notes.seen[key]; (ok && now.Sub(at) < noteRepeat) || notes.count >= notePerMinute {
		return false
	}
	if notes.seen == nil {
		notes.seen = map[string]time.Time{}
	}
	notes.seen[key] = now
	notes.count++
	return true
}

// noteText makes what a browser sent fit for one log line.
func noteText(s string, max int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

func (w *WebServer) handleLogNote(rw http.ResponseWriter, r *http.Request, s *Session) {
	var in struct{ Page, Level, Text string }
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 8<<10)).Decode(&in); err != nil {
		core.JsonError(rw, http.StatusBadRequest, "not a note")
		return
	}
	text, page := noteText(in.Text, noteRunes), noteText(in.Page, 40)
	if text != "" && noteAllowed(s.User+"\x00"+page+"\x00"+text, time.Now()) {
		logf := core.Errorf
		if in.Level == "warn" {
			logf = core.Warnf
		}
		logf("web %s page (%s): %s", page, s.User, text)
	}
	core.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}
