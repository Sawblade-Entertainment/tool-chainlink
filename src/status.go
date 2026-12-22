package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// `chainlink status` asks a running `chainlink serve` whether the Studio
// plugin has applied every change on disk, so an agent (or a script) can edit
// files and know when Studio has them before it play-tests.

const (
	// clientIdleLimit is how long a plugin may go without a poll in flight
	// before it counts as disconnected. A connected plugin always has one open
	// except while it applies a batch.
	clientIdleLimit = 10 * time.Second
	// clientForgetAfter drops plugins that stopped polling from the report.
	clientForgetAfter = 5 * time.Minute
	// maxSyncErrorLen caps the sync error a plugin reports on its poll URL.
	maxSyncErrorLen = 300
	// maxServeWarnings is how many recent serve warnings /status reports.
	maxServeWarnings = 20
	// lockReportMaxAge is how long a plugin's report that another Studio
	// holds the place lock counts. The plugin renews it every 10 seconds while
	// the holder is there, and ignores a lock that is 30 seconds stale.
	lockReportMaxAge = 30 * time.Second
	// maxLockUserLen caps the name of a lock's holder in a report.
	maxLockUserLen = 100
)

// pluginClient is what serve knows about one Studio plugin from its polls.
type pluginClient struct {
	polling  int       // /changes requests in flight
	lastSeen time.Time // start or end of the latest poll
	current  bool      // the latest poll named this serve session
	applied  uint64    // seq the plugin had applied at its latest poll (when current)
	err      string    // sync error the plugin reported, if any
	// lockedBy is the user whose Studio holds the place lock, as the plugin
	// reported at lockedAt: it is not syncing because of it.
	lockedBy string
	lockedAt time.Time
}

func (s *Server) beginPoll(id string, current bool, since uint64, syncErr string) {
	if len(syncErr) > maxSyncErrorLen {
		syncErr = syncErr[:maxSyncErrorLen]
	}
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if s.clients == nil {
		s.clients = map[string]*pluginClient{}
	}
	c := s.clients[id]
	if c == nil {
		c = &pluginClient{}
		s.clients[id] = c
	}
	c.polling++
	c.lastSeen = statusNow()
	c.current = current
	c.applied = 0
	if current {
		c.applied = since
	}
	c.err = syncErr
	c.lockedBy = "" // a plugin that polls holds the lock itself
}

// reportLock records that plugin id is kept from syncing by user's lock on
// the place, or with no user that it no longer is.
func (s *Server) reportLock(id, user string) {
	if r := []rune(user); len(r) > maxLockUserLen {
		user = string(r[:maxLockUserLen])
	}
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	c := s.clients[id]
	if c == nil {
		if user == "" {
			return
		}
		if s.clients == nil {
			s.clients = map[string]*pluginClient{}
		}
		c = &pluginClient{}
		s.clients[id] = c
	}
	c.lockedBy = user
	c.lockedAt = statusNow()
}

// handleLocked takes a plugin's report that another Studio holds the place
// lock (?client=<id>&user=<name>), or with an empty user that none does.
func (s *Server) handleLocked(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.reportLock(q.Get("client"), q.Get("user"))
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) endPoll(id string) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if c := s.clients[id]; c != nil {
		c.polling--
		c.lastSeen = statusNow()
	}
}

// statusNow is time.Now, swappable in tests.
var statusNow = time.Now

// ---------- Recent warnings ----------

type serveWarning struct {
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
}

var serveWarnings struct {
	mu   sync.Mutex
	list []serveWarning
}

// serveWarnf logs a serve warning and keeps it for /status, so an agent that
// can't see the serve terminal still learns about e.g. "restart serve".
func serveWarnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Printf("%s %s", logWarn(), msg)
	serveWarnings.mu.Lock()
	defer serveWarnings.mu.Unlock()
	serveWarnings.list = append(serveWarnings.list, serveWarning{Time: statusNow(), Message: msg})
	if n := len(serveWarnings.list); n > maxServeWarnings {
		serveWarnings.list = slices.Clone(serveWarnings.list[n-maxServeWarnings:])
	}
}

func recentServeWarnings() []serveWarning {
	serveWarnings.mu.Lock()
	defer serveWarnings.mu.Unlock()
	return append([]serveWarning{}, serveWarnings.list...)
}

// ---------- /status ----------

type StatusResponse struct {
	SessionID string         `json:"sessionId"`
	Seq       uint64         `json:"seq"`       // latest change serve has queued
	Pending   int            `json:"pending"`   // file changes waiting out the debounce or being read
	Reloading bool           `json:"reloading"` // a chain.toml / package reload is scheduled or running
	Clients   []ClientStatus `json:"clients"`
	InSync    bool           `json:"inSync"` // a plugin is connected and has applied everything
	Warnings  []serveWarning `json:"warnings"`
	// Code says why inSync is false: plugin-not-connected, place-locked,
	// sync-failed or sync-pending (see errcodes.go). It is absent when in sync.
	Code errorCode `json:"code,omitempty"`
}

type ClientStatus struct {
	ID         string    `json:"id,omitempty"`
	Connected  bool      `json:"connected"`
	LastSeen   time.Time `json:"lastSeen"`
	AppliedSeq uint64    `json:"appliedSeq"`
	Behind     uint64    `json:"behind"`              // queued changes the plugin has not applied
	Resyncing  bool      `json:"resyncing,omitempty"` // fetching a full snapshot (new connection or new serve)
	Error      string    `json:"error,omitempty"`
	// LockedBy is set for a plugin that is not connected because another
	// Studio holds the place lock: the name of that Studio's user.
	LockedBy string `json:"lockedBy,omitempty"`
}

func (s *Server) status() StatusResponse {
	s.mu.Lock()
	pending := len(s.pending)
	reloading := s.reloading
	s.mu.Unlock()
	// A resolve holds resolveMu from removing its pending entry until it has
	// queued its events, so count it as pending while it runs.
	if s.resolveMu.TryLock() {
		s.resolveMu.Unlock()
	} else {
		pending++
	}

	s.queue.mu.Lock()
	seq := s.queue.seq
	s.queue.mu.Unlock()

	out := StatusResponse{
		SessionID: s.queue.sessionID,
		Seq:       seq,
		Pending:   pending,
		Reloading: reloading,
		Clients:   []ClientStatus{},
		Warnings:  recentServeWarnings(),
	}

	now := statusNow()
	s.clientsMu.Lock()
	for id, c := range s.clients {
		locked := c.lockedBy != "" && now.Sub(c.lockedAt) <= lockReportMaxAge
		if c.polling == 0 && now.Sub(c.lastSeen) > clientForgetAfter && !locked {
			delete(s.clients, id)
			continue
		}
		cs := ClientStatus{
			ID: id,
			// A plugin that lost the lock has stopped syncing, whenever it last polled.
			Connected: !locked && (c.polling > 0 || now.Sub(c.lastSeen) <= clientIdleLimit),
			LastSeen:  c.lastSeen,
			Error:     c.err,
		}
		if locked {
			cs.LockedBy = c.lockedBy
			if c.lockedAt.After(cs.LastSeen) {
				cs.LastSeen = c.lockedAt
			}
		}
		// A poll from another session (or none yet) has applied nothing of this one.
		if c.current && c.applied <= seq {
			cs.AppliedSeq = c.applied
		}
		cs.Behind = seq - cs.AppliedSeq
		cs.Resyncing = !c.current
		out.Clients = append(out.Clients, cs)
	}
	s.clientsMu.Unlock()
	slices.SortFunc(out.Clients, func(a, b ClientStatus) int { return strings.Compare(a.ID, b.ID) })

	out.InSync = statusInSync(out)
	out.Code = statusCode(out)
	return out
}

// statusInSync: nothing waiting in serve, at least one plugin connected, and
// every connected plugin has applied every change without a sync error.
func statusInSync(st StatusResponse) bool {
	if st.Pending > 0 || st.Reloading {
		return false
	}
	connected := 0
	for _, c := range st.Clients {
		if !c.Connected {
			continue
		}
		connected++
		if c.Behind > 0 || c.Resyncing || c.Error != "" {
			return false
		}
	}
	return connected > 0
}

// statusCode names why st is not in sync, or is "" when it is. What blocks
// everything else comes first: without a connected plugin nothing can sync,
// and a plugin that failed stays behind until it reconnects.
func statusCode(st StatusResponse) errorCode {
	if st.InSync {
		return ""
	}
	connected, failed := 0, false
	for _, c := range st.Clients {
		if c.Connected {
			connected++
			failed = failed || c.Error != ""
		}
	}
	switch {
	case connected == 0 && statusLockedBy(st) != "":
		return codePlaceLocked
	case connected == 0:
		return codePluginNotConnected
	case failed:
		return codeSyncFailed
	}
	return codeSyncPending
}

// statusLockedBy returns the user whose Studio holds the place lock, as a
// plugin that is kept from connecting reported it, or "".
func statusLockedBy(st StatusResponse) string {
	for _, c := range st.Clients {
		if !c.Connected && c.LockedBy != "" {
			return c.LockedBy
		}
	}
	return ""
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.status())
}

// ---------- chainlink status ----------

var (
	statusHTTPClient           = &http.Client{Timeout: 5 * time.Second}
	statusSleep                = time.Sleep
	statusOut        io.Writer = os.Stdout
)

// errNotInSync makes `chainlink status` exit 1 without an "error:" line when
// it already printed why.
var errNotInSync = errors.New("not in sync")

// serveAddress reads the port and token `chainlink serve` uses from
// chainlink.json without loading (and warning about) the rest of the config.
func serveAddress() (port int, token string) {
	port = defaultConfig().Port
	data, err := os.ReadFile(configFileName)
	if err != nil {
		return port, ""
	}
	var file ProjectConfig
	if json.Unmarshal(data, &file) != nil {
		return port, ""
	}
	if file.Port != 0 {
		port = file.Port
	}
	return port, file.Token
}

func fetchServeStatus(port int, token string) (StatusResponse, error) {
	var st StatusResponse
	url := fmt.Sprintf("http://127.0.0.1:%d/status", port)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return st, err
	}
	if token != "" {
		req.Header.Set("X-ChainLink-Token", token)
	}
	resp, err := statusHTTPClient.Do(req)
	if err != nil {
		return st, codedf(codeServeNotRunning, "chainlink serve is not running on 127.0.0.1:%d (start it with `chainlink serve` in the project folder)", port)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return st, codedf(codeServeTokenRejected, "chainlink serve on port %d rejected the token in %s", port, configFileName)
	case http.StatusNotFound:
		return st, codedf(codeServeOutdated, "the chainlink serve on port %d is too old to report status; restart it with this chainlink", port)
	default:
		return st, fmt.Errorf("chainlink serve on port %d answered HTTP %d", port, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return st, fmt.Errorf("could not read the status from chainlink serve: %w", err)
	}
	return st, nil
}

func handleStatus(args []string) error {
	fs := newFlags("status", "[--wait] [--timeout <d>] [-p <port>]")
	wait := fs.Bool("wait", false, "wait until Studio has applied every change")
	timeout := fs.Duration("timeout", 30*time.Second, "how long --wait waits")
	portFlag := portFlags(fs.FlagSet, "the port chainlink serve listens on (default: chainlink.json's port, or 8013)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := fs.NoArgs(); err != nil {
		return err
	}
	if err := checkPort(*portFlag); err != nil {
		return err
	}

	port, token := serveAddress()
	if *portFlag != 0 {
		port = *portFlag
	}
	var st StatusResponse
	var err error
	if *wait {
		st, err = waitForSync(port, token, *timeout)
	} else {
		st, err = fetchServeStatus(port, token)
	}
	if err != nil {
		return err
	}
	st.Code = statusCode(st) // here too: an older serve doesn't send it

	if jsonMode {
		if err := encodeJSONLine(statusOut, st); err != nil {
			return err
		}
	} else {
		printStatus(statusOut, st, port, *wait)
	}
	if !st.InSync {
		return errNotInSync
	}
	return nil
}

// waitForSync polls serve until it reports in sync or timeout passes. It
// first waits out the file watcher's debounce, so a file saved just before
// the command runs has been seen.
func waitForSync(port int, token string, timeout time.Duration) (StatusResponse, error) {
	statusSleep(2 * debounceWindow)
	deadline := statusNow().Add(timeout)
	for {
		st, err := fetchServeStatus(port, token)
		if err != nil || st.InSync || !statusNow().Before(deadline) {
			return st, err
		}
		statusSleep(100 * time.Millisecond)
	}
}

func printStatus(w io.Writer, st StatusResponse, port int, waited bool) {
	line := func(verb, color, format string, args ...any) {
		fmt.Fprintf(w, "%s %s\n", statusVerb(colorOut, verb, color), fmt.Sprintf(format, args...))
	}
	hint := func(format string, args ...any) {
		fmt.Fprintf(w, "%*s %s\n", statusVerbWidth, "", dim(fmt.Sprintf(format, args...)))
	}

	line("Serve", sgrCyan, "running on 127.0.0.1:%d %s", port, dim(fmt.Sprintf("(change %d)", st.Seq)))
	if st.Pending > 0 {
		line("Pending", sgrYellow, "%d file change(s) not queued yet", st.Pending)
	}
	if st.Reloading {
		line("Pending", sgrYellow, "reloading chain.toml / packages")
	}

	connected, failed := 0, false
	for _, c := range st.Clients {
		if c.Connected {
			connected++
			failed = failed || c.Error != ""
		}
	}
	lockedBy := statusLockedBy(st)
	if connected == 0 && lockedBy != "" {
		line("Studio", sgrRed, "locked by %s", lockedBy)
		hint("%s is syncing this place with ChainLink. Press Connect in the plugin once they disconnect.", lockedBy)
	} else if connected == 0 {
		line("Studio", sgrRed, "no plugin connected")
		hint("Open the place in Studio and press Connect in the ChainLink plugin.")
	}
	now := statusNow()
	for _, c := range st.Clients {
		switch {
		case !c.Connected:
			if connected == 0 && lockedBy == "" {
				hint("A plugin last polled %s ago.", now.Sub(c.LastSeen).Round(time.Second))
			}
		case c.Error != "":
			line("Studio", sgrRed, "sync failed: %s", c.Error)
			hint("Fix the cause, then Disconnect and Connect in the ChainLink plugin to resync everything.")
		case c.Resyncing:
			line("Studio", sgrYellow, "receiving a full sync")
		case c.Behind > 0:
			line("Studio", sgrYellow, "%d change(s) not applied yet", c.Behind)
		default:
			line("Studio", sgrGreen, "applied every change")
		}
		if c.Connected && c.ID == "" {
			hint("This ChainLink plugin is too old to report sync errors; run `chainlink self-install` and restart Studio.")
		}
	}

	if n := len(st.Warnings); n > 0 {
		shown := st.Warnings[max(0, n-5):]
		line("Warnings", sgrYellow, "%d recent %s", n, dim("(latest last)"))
		for _, wn := range shown {
			hint("%s  %s", wn.Time.Local().Format("15:04:05"), wn.Message)
		}
	}

	if st.InSync {
		line("In sync", sgrGreen, "Studio has every change on disk")
	} else if waited {
		line("Not synced", sgrRed, "Studio still doesn't have every change")
	} else if connected > 0 && !failed {
		line("Not synced", sgrYellow, "Studio doesn't have every change yet %s", dim("(`chainlink status --wait` waits for it)"))
	} else {
		line("Not synced", sgrRed, "Studio doesn't have every change")
	}
}
