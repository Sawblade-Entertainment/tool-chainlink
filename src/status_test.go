package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// statusStartPoll opens a long poll on /changes the way the plugin does and
// waits until serve has registered it (a poll from another session is
// answered at once with a snapshot). Cancel it with the returned func.
func statusStartPoll(t *testing.T, ts *httptest.Server, s *Server, client, session string, since uint64, syncErr string) func() {
	t.Helper()
	q := url.Values{}
	q.Set("since", fmt.Sprint(since))
	q.Set("session", session)
	if client != "" {
		q.Set("client", client)
	}
	if syncErr != "" {
		q.Set("error", syncErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/changes?"+q.Encode(), nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.clientsMu.Lock()
		c := s.clients[client]
		var registered bool
		if session == s.queue.sessionID {
			registered = c != nil && c.polling > 0 && c.current && c.applied == since
		} else {
			registered = c != nil && !c.current
		}
		s.clientsMu.Unlock()
		if registered {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("poll never reached serve")
		}
		time.Sleep(5 * time.Millisecond)
	}
	stop := func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

func statusResetWarnings(t *testing.T) {
	t.Helper()
	serveWarnings.mu.Lock()
	old := serveWarnings.list
	serveWarnings.list = nil
	serveWarnings.mu.Unlock()
	t.Cleanup(func() {
		serveWarnings.mu.Lock()
		serveWarnings.list = old
		serveWarnings.mu.Unlock()
	})
}

func TestStatusNoPlugin(t *testing.T) {
	s := serveNewServer(t, defaultConfig())
	st := s.status()
	if st.InSync || len(st.Clients) != 0 || st.SessionID != s.queue.sessionID {
		t.Fatalf("status = %+v", st)
	}
}

func TestStatusTracksAppliedChanges(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	s.queue.Push(Event{Op: "UPDATE"}, Event{Op: "UPDATE"})

	stop := statusStartPoll(t, ts, s, "a", s.queue.sessionID, 2, "")
	st := s.status()
	if !st.InSync || len(st.Clients) != 1 || st.Clients[0].AppliedSeq != 2 || st.Clients[0].Behind != 0 {
		t.Fatalf("caught-up plugin: %+v", st)
	}

	// The plugin is handed the new event; until its next poll it hasn't applied it.
	s.queue.Push(Event{Op: "UPDATE"})
	stop()
	st = s.status()
	if st.InSync || st.Clients[0].Behind != 1 || !st.Clients[0].Connected {
		t.Fatalf("plugin behind: %+v", st)
	}

	statusStartPoll(t, ts, s, "a", s.queue.sessionID, 3, "")
	if st = s.status(); !st.InSync {
		t.Fatalf("plugin caught up again: %+v", st)
	}
}

func TestStatusEveryConnectedPluginMustBeCaughtUp(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	s.queue.Push(Event{Op: "UPDATE"})

	statusStartPoll(t, ts, s, "a", s.queue.sessionID, 1, "")
	statusStartPoll(t, ts, s, "b", "old-session", 7, "")
	st := s.status()
	if st.InSync || len(st.Clients) != 2 {
		t.Fatalf("status = %+v", st)
	}
	b := st.Clients[1]
	if b.ID != "b" || !b.Resyncing || b.AppliedSeq != 0 || b.Behind != 1 {
		t.Fatalf("plugin from another session: %+v", b)
	}
}

func TestStatusResyncingFreshQueue(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	// Nothing queued yet, but a plugin's first poll gets a snapshot it hasn't applied.
	statusStartPoll(t, ts, s, "a", "", 0, "")
	if st := s.status(); st.InSync || !st.Clients[0].Resyncing {
		t.Fatalf("status = %+v", st)
	}
}

func TestStatusSyncError(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	long := strings.Repeat("x", maxSyncErrorLen+50)
	statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, long)
	st := s.status()
	if st.InSync || len(st.Clients[0].Error) != maxSyncErrorLen {
		t.Fatalf("status = %+v", st)
	}
}

func TestStatusPendingAndReloading(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, "")

	s.mu.Lock()
	s.pending["shared/a.luau"] = time.AfterFunc(time.Hour, func() {})
	s.mu.Unlock()
	if st := s.status(); st.InSync || st.Pending != 1 {
		t.Fatalf("pending file: %+v", st)
	}
	s.mu.Lock()
	s.pending["shared/a.luau"].Stop()
	delete(s.pending, "shared/a.luau")
	s.reloading = true
	s.mu.Unlock()
	if st := s.status(); st.InSync || !st.Reloading {
		t.Fatalf("reloading: %+v", st)
	}
	s.mu.Lock()
	s.reloading = false
	s.mu.Unlock()

	s.resolveMu.Lock()
	st := s.status()
	s.resolveMu.Unlock()
	if st.InSync || st.Pending != 1 {
		t.Fatalf("resolve running: %+v", st)
	}
	if st := s.status(); !st.InSync {
		t.Fatalf("idle: %+v", st)
	}
}

func TestStatusIdleAndForgottenPlugins(t *testing.T) {
	s := serveNewServer(t, defaultConfig())
	now := time.Now()
	old := statusNow
	statusNow = func() time.Time { return now }
	t.Cleanup(func() { statusNow = old })

	s.beginPoll("a", true, 0, "")
	s.endPoll("a")
	if st := s.status(); !st.Clients[0].Connected || !st.InSync {
		t.Fatalf("between polls: %+v", st)
	}
	now = now.Add(clientIdleLimit + time.Second)
	if st := s.status(); st.Clients[0].Connected || st.InSync {
		t.Fatalf("idle plugin: %+v", st)
	}
	now = now.Add(clientForgetAfter)
	if st := s.status(); len(st.Clients) != 0 {
		t.Fatalf("forgotten plugin: %+v", st)
	}
}

func TestServeWarnfKeepsRecentWarnings(t *testing.T) {
	statusResetWarnings(t)
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for i := range maxServeWarnings + 3 {
		serveWarnf("warning %d", i)
	}
	got := recentServeWarnings()
	if len(got) != maxServeWarnings || got[0].Message != "warning 3" || got[len(got)-1].Message != fmt.Sprintf("warning %d", maxServeWarnings+2) {
		t.Fatalf("warnings = %+v", got)
	}

	s := serveNewServer(t, defaultConfig())
	if st := s.status(); len(st.Warnings) != maxServeWarnings {
		t.Fatalf("status warnings = %d", len(st.Warnings))
	}
}

func TestStatusEndpointNeedsToken(t *testing.T) {
	cfg := defaultConfig()
	cfg.Token = "secret"
	s := serveNewServer(t, cfg)
	ts := serveHTTP(t, s)
	resp, err := http.Get(ts.URL + "/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

// statusCommandSetup points `chainlink status` at ts through a chainlink.json
// in a temp project folder and captures its output.
func statusCommandSetup(t *testing.T, ts *httptest.Server, token string) *bytes.Buffer {
	t.Helper()
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := fmt.Sprintf(`{"port": %s, "token": %q}`, u.Port(), token)
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	var out bytes.Buffer
	oldOut, oldSleep := statusOut, statusSleep
	statusOut = &out
	statusSleep = func(time.Duration) {}
	t.Cleanup(func() { statusOut, statusSleep = oldOut, oldSleep })
	return &out
}

func TestStatusCommand(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	statusResetWarnings(t)
	cfg := defaultConfig()
	cfg.Token = "tok"
	s := serveNewServer(t, cfg)
	ts := serveHTTP(t, s)
	out := statusCommandSetup(t, ts, "tok")

	if err := handleStatus(nil); !errors.Is(err, errNotInSync) {
		t.Fatalf("no plugin: err = %v", err)
	}
	if !strings.Contains(out.String(), "no plugin connected") {
		t.Errorf("no plugin output:\n%s", out)
	}

	serveWarnf("roots changed; restart serve to apply them.")
	q := url.Values{"session": {s.queue.sessionID}, "since": {"0"}, "client": {"a"}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/changes?"+q.Encode(), nil)
		req.Header.Set("X-ChainLink-Token", "tok")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()

	// --wait returns once the plugin's poll is registered.
	out.Reset()
	if err := handleStatus([]string{"--wait", "--timeout", "5s"}); err != nil {
		t.Fatalf("--wait: %v\n%s", err, out)
	}
	for _, want := range []string{"applied every change", "In sync", "restart serve"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	out.Reset()
	if err := handleStatus([]string{"--json"}); err != nil {
		t.Fatal(err)
	}
	var st StatusResponse
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || !st.InSync || st.Clients[0].ID != "a" {
		t.Fatalf("--json: %v %+v\n%s", err, st, out)
	}
}

func TestStatusCommandWaitTimesOut(t *testing.T) {
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	out := statusCommandSetup(t, ts, "")
	if err := handleStatus([]string{"--wait", "--timeout", "0s"}); !errors.Is(err, errNotInSync) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(out.String(), "still doesn't have every change") {
		t.Errorf("output:\n%s", out)
	}
}

func TestStatusCommandErrors(t *testing.T) {
	cfg := defaultConfig()
	cfg.Token = "right"
	s := serveNewServer(t, cfg)
	ts := serveHTTP(t, s)
	statusCommandSetup(t, ts, "wrong")
	if err := handleStatus(nil); err == nil || !strings.Contains(err.Error(), "rejected the token") {
		t.Fatalf("bad token: %v", err)
	}

	ts.Close()
	if err := handleStatus(nil); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("no serve: %v", err)
	}

	if err := handleStatus([]string{"extra"}); err == nil {
		t.Fatal("extra argument accepted")
	}
}

func TestStatusCommandPortFlag(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	statusResetWarnings(t)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	out := statusCommandSetup(t, ts, "")
	u, _ := url.Parse(ts.URL)

	// chainlink.json names a port nothing listens on; -p points at the real one.
	if err := os.WriteFile(configFileName, []byte(`{"port": 1}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := handleStatus([]string{"-p", u.Port()}); !errors.Is(err, errNotInSync) {
		t.Fatalf("-p %s: err = %v\n%s", u.Port(), err, out)
	}
	if !strings.Contains(out.String(), "no plugin connected") {
		t.Errorf("output:\n%s", out)
	}
	if err := handleStatus([]string{"-p", "99999"}); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Errorf("-p 99999: err = %v", err)
	}
}

// ---------- Place lock reports ----------

// statusReportLock reports to serve, as a plugin does, that user's Studio
// holds the place lock (or with no user, that none does).
func statusReportLock(t *testing.T, ts *httptest.Server, token, client, user string) int {
	t.Helper()
	q := url.Values{"client": {client}, "user": {user}}
	req, err := http.NewRequest("GET", ts.URL+"/locked?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("X-ChainLink-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// statusSetNow makes serve's clock return what the returned pointer holds.
func statusSetNow(t *testing.T) *time.Time {
	t.Helper()
	now := time.Now()
	old := statusNow
	statusNow = func() time.Time { return now }
	t.Cleanup(func() { statusNow = old })
	return &now
}

func TestStatusLockReport(t *testing.T) {
	now := statusSetNow(t)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)

	if code := statusReportLock(t, ts, "", "b", "Ada"); code != http.StatusOK {
		t.Fatalf("report: HTTP %d", code)
	}
	st := s.status()
	if len(st.Clients) != 1 {
		t.Fatalf("status = %+v", st)
	}
	c := st.Clients[0]
	if c.ID != "b" || c.Connected || c.LockedBy != "Ada" || !c.LastSeen.Equal(*now) {
		t.Errorf("locked-out plugin = %+v", c)
	}
	if st.InSync || st.Code != codePlaceLocked {
		t.Errorf("inSync %v, code %q", st.InSync, st.Code)
	}

	// The plugin renews the report while the holder is there; one that is
	// not renewed stops counting, and a plugin that never polled is forgotten.
	*now = now.Add(lockReportMaxAge)
	if st = s.status(); st.Code != codePlaceLocked {
		t.Errorf("at the age limit: code %q", st.Code)
	}
	*now = now.Add(time.Second)
	if st = s.status(); st.Code != codePluginNotConnected || len(st.Clients) != 0 {
		t.Errorf("stale report: %+v", st)
	}

	// The holder disconnected: the plugin says so, and nothing waits for the age limit.
	statusReportLock(t, ts, "", "b", "Ada")
	statusReportLock(t, ts, "", "b", "")
	if st = s.status(); st.Code != codePluginNotConnected {
		t.Errorf("after the lock was cleared: %+v", st)
	}
	// Clearing a lock nobody reported adds no client.
	statusReportLock(t, ts, "", "never-seen", "")
	if st = s.status(); len(st.Clients) != 0 {
		t.Errorf("clients = %+v", st.Clients)
	}

	long := strings.Repeat("é", maxLockUserLen+20)
	statusReportLock(t, ts, "", "b", long)
	if got := s.status().Clients[0].LockedBy; len([]rune(got)) != maxLockUserLen {
		t.Errorf("holder name is %d runes long", len([]rune(got)))
	}
}

// A plugin that had been syncing and then lost the lock stops counting as
// connected at once, and connecting again clears the report.
func TestStatusLockReportFromAPluginThatWasSyncing(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)

	stop := statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, "")
	if st := s.status(); !st.InSync || st.Code != "" {
		t.Fatalf("syncing plugin: %+v", st)
	}
	stop()
	statusReportLock(t, ts, "", "a", "Ada")
	st := s.status()
	if st.InSync || st.Clients[0].Connected || st.Code != codePlaceLocked {
		t.Errorf("after losing the lock: %+v", st)
	}

	statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, "")
	if st = s.status(); !st.InSync || st.Clients[0].LockedBy != "" {
		t.Errorf("after connecting again: %+v", st)
	}
}

// With the holder's own plugin on this serve (a second Studio window), the
// window that is locked out changes nothing.
func TestStatusLockedOutBesideTheHolder(t *testing.T) {
	serveSetLongPoll(t, time.Minute)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	statusStartPoll(t, ts, s, "holder", s.queue.sessionID, 0, "")
	statusReportLock(t, ts, "", "second-window", "Ada")
	st := s.status()
	if !st.InSync || st.Code != "" || len(st.Clients) != 2 || st.Clients[1].LockedBy != "Ada" {
		t.Errorf("status = %+v", st)
	}
}

func TestStatusLockReportNeedsTheToken(t *testing.T) {
	cfg := defaultConfig()
	cfg.Token = "tok"
	s := serveNewServer(t, cfg)
	ts := serveHTTP(t, s)
	if code := statusReportLock(t, ts, "wrong", "b", "Ada"); code != http.StatusUnauthorized {
		t.Errorf("wrong token: HTTP %d", code)
	}
	if st := s.status(); len(st.Clients) != 0 {
		t.Errorf("a report without the token was kept: %+v", st.Clients)
	}
	if code := statusReportLock(t, ts, "tok", "b", "Ada"); code != http.StatusOK {
		t.Errorf("right token: HTTP %d", code)
	}
}

func TestStatusCommandSaysWhoHoldsTheLock(t *testing.T) {
	statusResetWarnings(t)
	s := serveNewServer(t, defaultConfig())
	ts := serveHTTP(t, s)
	out := statusCommandSetup(t, ts, "")
	statusReportLock(t, ts, "", "b", "Ada")

	if err := handleStatus(nil); !errors.Is(err, errNotInSync) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"locked by Ada", "once they disconnect", "Not synced"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"no plugin connected", "last polled"} {
		if strings.Contains(out.String(), not) {
			t.Errorf("output has %q:\n%s", not, out)
		}
	}
}
