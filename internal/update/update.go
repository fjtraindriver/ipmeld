// Package update downloads fresh copies of the ip2region and DB-IP Lite
// databases, validates them, swaps them in atomically and asks the server
// to reload its query engine. A failed or invalid download never touches
// the data currently being served.
package update

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fjtraindriver/ipmeld/internal/geo"
	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	"github.com/oschwald/maxminddb-golang/v2"
)

const (
	dbipURLTemplate = "https://download.db-ip.com/free/dbip-%s-lite-%s.mmdb.gz"
	xdbURLTemplate  = "https://raw.githubusercontent.com/lionsoul2014/ip2region/master/data/%s"

	// HistoryFile is the append-only JSONL log of update checks kept in the
	// data directory, so a failure can still be traced after a restart
	// (the in-memory Status only holds the most recent check).
	HistoryFile = "update-history.jsonl"
	// MaxHistoryEntries caps HistoryFile; older entries are dropped.
	MaxHistoryEntries = 100
)

type Status struct {
	Running     bool      `json:"running"`
	LastCheck   time.Time `json:"last_check,omitempty"`
	LastSuccess time.Time `json:"last_success,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	Updated     []string  `json:"updated,omitempty"`
}

// StepResult is the outcome of checking one database file.
type StepResult struct {
	Name    string `json:"name"`
	Updated bool   `json:"updated"`
	Error   string `json:"error,omitempty"`
}

// HistoryEntry is one persisted update check, one JSON line in HistoryFile.
type HistoryEntry struct {
	CheckedAt  time.Time    `json:"checked_at"`
	DurationMs int64        `json:"duration_ms"`
	Success    bool         `json:"success"`
	Updated    []string     `json:"updated,omitempty"`
	Errors     []string     `json:"errors,omitempty"`
	Steps      []StepResult `json:"steps"`
}

type Updater struct {
	dir    string
	client *http.Client
	reload func() error

	runMu    sync.Mutex
	statusMu sync.RWMutex
	status   Status
}

func New(dir string, reload func() error) *Updater {
	return &Updater{
		dir:    dir,
		client: &http.Client{Timeout: 15 * time.Minute},
		reload: reload,
	}
}

func (u *Updater) Status() Status {
	u.statusMu.RLock()
	defer u.statusMu.RUnlock()
	return u.status
}

func (u *Updater) setStatus(fn func(*Status)) {
	u.statusMu.Lock()
	defer u.statusMu.Unlock()
	fn(&u.status)
}

// Loop runs periodic checks until ctx is done.
func (u *Updater) Loop(ctx context.Context, every time.Duration, onStart bool) {
	if onStart {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		if err := u.Run(ctx); err != nil {
			log.Printf("update: initial check failed: %v", err)
		}
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := u.Run(ctx); err != nil {
				log.Printf("update: check failed: %v", err)
			}
		}
	}
}

// Run performs one full check of all four databases. It is safe to call
// concurrently; overlapping calls are serialized. Every run — successful,
// partially failed or fully failed — is appended to HistoryFile so the
// failure remains traceable after a restart.
func (u *Updater) Run(ctx context.Context) error {
	u.runMu.Lock()
	defer u.runMu.Unlock()

	started := time.Now()
	u.setStatus(func(s *Status) {
		s.Running = true
		s.LastCheck = started
		s.Updated = nil
	})
	defer u.setStatus(func(s *Status) { s.Running = false })

	var updated []string
	var errs []string
	var results []StepResult
	steps := []struct {
		name string
		fn   func(context.Context) (bool, error)
	}{
		{geo.FileCityDB, func(c context.Context) (bool, error) { return u.updateDBIP(c, "city", geo.FileCityDB) }},
		{geo.FileASNDB, func(c context.Context) (bool, error) { return u.updateDBIP(c, "asn", geo.FileASNDB) }},
		{geo.FileXDBv4, func(c context.Context) (bool, error) { return u.updateXDB(c, geo.FileXDBv4, xdb.IPv4) }},
		{geo.FileXDBv6, func(c context.Context) (bool, error) { return u.updateXDB(c, geo.FileXDBv6, xdb.IPv6) }},
	}
	for _, step := range steps {
		changed, err := step.fn(ctx)
		res := StepResult{Name: step.name, Updated: changed}
		if err != nil {
			res.Error = err.Error()
			errs = append(errs, fmt.Sprintf("%s: %v", step.name, err))
			log.Printf("update: %s: %v", step.name, err)
			results = append(results, res)
			continue
		}
		if changed {
			updated = append(updated, step.name)
			log.Printf("update: %s updated", step.name)
		}
		results = append(results, res)
	}

	if len(updated) > 0 && u.reload != nil {
		if err := u.reload(); err != nil {
			log.Printf("update: reload: %v", err)
			errs = append(errs, fmt.Sprintf("reload: %v", err))
		}
	}
	if len(errs) == 0 && len(updated) == 0 {
		log.Printf("update: check completed, no databases changed")
	}

	u.setStatus(func(s *Status) {
		s.Updated = updated
		if len(errs) == 0 {
			s.LastSuccess = time.Now()
			s.LastError = ""
		} else {
			s.LastError = strings.Join(errs, "; ")
		}
	})

	entry := HistoryEntry{
		CheckedAt:  started,
		DurationMs: time.Since(started).Milliseconds(),
		Success:    len(errs) == 0,
		Updated:    updated,
		Errors:     errs,
		Steps:      results,
	}
	if err := u.appendHistory(entry); err != nil {
		// History is an audit aid only; losing it must not fail the check.
		log.Printf("update: write history: %v", err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// HistoryPath returns the full path of the persisted update history.
func (u *Updater) HistoryPath() string {
	return filepath.Join(u.dir, HistoryFile)
}

// appendHistory appends one entry as a JSON line and trims the file to the
// most recent MaxHistoryEntries entries. Callers must hold runMu (Run does).
func (u *Updater) appendHistory(entry HistoryEntry) error {
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return err
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(u.HistoryPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return u.trimHistory()
}

func (u *Updater) trimHistory() error {
	lines, err := readHistoryLines(u.HistoryPath())
	if err != nil {
		return err
	}
	if len(lines) <= MaxHistoryEntries {
		return nil
	}
	lines = lines[len(lines)-MaxHistoryEntries:]
	tmp, err := os.CreateTemp(u.dir, ".history-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	for _, l := range lines {
		if _, err := tmp.WriteString(l + "\n"); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), u.HistoryPath())
}

func readHistoryLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	return lines, sc.Err()
}

// History returns persisted entries, newest first. limit <= 0 means 20;
// the result never exceeds MaxHistoryEntries. A missing history file is
// an empty history, not an error; corrupt lines are skipped.
func (u *Updater) History(limit int) ([]HistoryEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > MaxHistoryEntries {
		limit = MaxHistoryEntries
	}
	lines, err := readHistoryLines(u.HistoryPath())
	if err != nil {
		return nil, err
	}
	var out []HistoryEntry
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		var e HistoryEntry
		if err := json.Unmarshal([]byte(lines[i]), &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	if out == nil {
		out = []HistoryEntry{}
	}
	return out, nil
}

// --- DB-IP ----------------------------------------------------------------

func (u *Updater) updateDBIP(ctx context.Context, kind, canonical string) (bool, error) {
	now := time.Now()
	periods := []string{now.Format("2006-01"), now.AddDate(0, -1, 0).Format("2006-01")}
	var lastErr error
	for _, period := range periods {
		url := fmt.Sprintf(dbipURLTemplate, kind, period)
		tmp, err := u.downloadGzip(ctx, url)
		if err != nil {
			lastErr = err
			continue // a 404 early in the month falls back to last month's file
		}
		changed, err := u.installIfChanged(tmp, canonical, func(path string) error {
			return validateMMDB(path, kind)
		})
		if err != nil {
			return false, err
		}
		return changed, nil
	}
	return false, lastErr
}

func validateMMDB(path, kind string) error {
	r, err := maxminddb.Open(path)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer r.Close()
	if kind == "asn" {
		var rec struct {
			Number uint32 `maxminddb:"autonomous_system_number"`
		}
		res := r.Lookup(netip.MustParseAddr("8.8.8.8"))
		if !res.Found() || res.Decode(&rec) != nil || rec.Number != 15169 {
			return fmt.Errorf("sample lookup for 8.8.8.8 failed")
		}
		return nil
	}
	var rec struct {
		Country struct {
			ISOCode string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
	}
	for ip, want := range map[string]string{"223.5.5.5": "CN", "8.8.8.8": "US"} {
		res := r.Lookup(netip.MustParseAddr(ip))
		if !res.Found() || res.Decode(&rec) != nil || rec.Country.ISOCode != want {
			return fmt.Errorf("sample lookup for %s: got %q, want %q", ip, rec.Country.ISOCode, want)
		}
	}
	return nil
}

// --- ip2region --------------------------------------------------------------

func (u *Updater) updateXDB(ctx context.Context, canonical string, version *xdb.Version) (bool, error) {
	url := fmt.Sprintf(xdbURLTemplate, canonical)
	tmp, err := u.download(ctx, url)
	if err != nil {
		return false, err
	}
	return u.installIfChanged(tmp, canonical, func(path string) error {
		return validateXDB(path, version)
	})
}

func validateXDB(path string, version *xdb.Version) error {
	if err := xdb.VerifyFromFile(path); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	buff, err := xdb.LoadContentFromFile(path)
	if err != nil {
		return err
	}
	s, err := xdb.NewWithBuffer(version, buff)
	if err != nil {
		return err
	}
	defer s.Close()
	if version.Id == 4 {
		raw, err := s.Search("223.5.5.5")
		if err != nil || !strings.Contains(raw, "中国") {
			return fmt.Errorf("sample lookup for 223.5.5.5: %q", raw)
		}
		return nil
	}
	raw, err := s.Search("2001:4860:4860::8888")
	if err != nil || raw == "" {
		return fmt.Errorf("sample lookup for 2001:4860:4860::8888 failed: %v", err)
	}
	return nil
}

// --- download & install -----------------------------------------------------

func (u *Updater) download(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.CreateTemp(u.dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (u *Updater) downloadGzip(ctx context.Context, url string) (string, error) {
	gzPath, err := u.download(ctx, url)
	if err != nil {
		return "", err
	}
	defer os.Remove(gzPath)
	gz, err := os.Open(gzPath)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	zr, err := gzip.NewReader(gz)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(u.dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, zr); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// installIfChanged validates the downloaded file, compares it with the
// current one and, if different, backs the current one up and atomically
// renames the new file into place.
func (u *Updater) installIfChanged(tmpPath, canonical string, validate func(string) error) (bool, error) {
	defer os.Remove(tmpPath)
	if err := validate(tmpPath); err != nil {
		return false, fmt.Errorf("validation failed: %w", err)
	}
	dst := filepath.Join(u.dir, canonical)
	if _, err := os.Stat(dst); err == nil {
		newSum, err := sha256File(tmpPath)
		if err != nil {
			return false, err
		}
		oldSum, err := sha256File(dst)
		if err != nil {
			return false, err
		}
		if newSum == oldSum {
			return false, nil
		}
		backupDir := filepath.Join(u.dir, geo.BackupDir)
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return false, err
		}
		backup := filepath.Join(backupDir, canonical+"."+time.Now().Format("20060102150405"))
		if err := os.Rename(dst, backup); err != nil {
			return false, err
		}
		u.pruneBackups(backupDir, canonical, 2)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return false, err
	}
	return true, nil
}

func (u *Updater) pruneBackups(dir, canonical string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), canonical+".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // timestamp suffix sorts chronologically
	for len(names) > keep {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}
