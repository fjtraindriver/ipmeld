package update

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func entry(i int, success bool) HistoryEntry {
	return HistoryEntry{
		CheckedAt:  time.Unix(int64(1_700_000_000+i), 0).UTC(),
		DurationMs: int64(i),
		Success:    success,
		Steps:      []StepResult{{Name: "dbip-city-lite.mmdb", Updated: success}},
	}
}

func TestHistoryPersistsAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	u := New(dir, nil)
	if err := u.appendHistory(entry(1, false)); err != nil {
		t.Fatal(err)
	}
	if err := u.appendHistory(entry(2, true)); err != nil {
		t.Fatal(err)
	}

	// A fresh Updater over the same directory simulates a restart: the
	// in-memory Status is gone, the history must still be readable.
	u2 := New(dir, nil)
	hist, err := u2.History(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 2 {
		t.Fatalf("got %d entries, want 2", len(hist))
	}
	if !hist[0].Success || hist[1].Success {
		t.Fatalf("newest-first order broken: %+v", hist)
	}
	if _, err := os.Stat(filepath.Join(dir, HistoryFile)); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryTrimsToMax(t *testing.T) {
	dir := t.TempDir()
	u := New(dir, nil)
	for i := 0; i < MaxHistoryEntries+5; i++ {
		if err := u.appendHistory(entry(i, true)); err != nil {
			t.Fatal(err)
		}
	}
	lines, err := readHistoryLines(u.HistoryPath())
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != MaxHistoryEntries {
		t.Fatalf("file has %d lines, want %d", len(lines), MaxHistoryEntries)
	}
	hist, err := u.History(1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != MaxHistoryEntries {
		t.Fatalf("History returned %d, want %d", len(hist), MaxHistoryEntries)
	}
	// Oldest surviving entry is #5 (0-based), newest is the last appended.
	if hist[len(hist)-1].DurationMs != 5 {
		t.Fatalf("oldest surviving = %d ms, want 5", hist[len(hist)-1].DurationMs)
	}
}

func TestHistoryMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	u := New(dir, nil)
	hist, err := u.History(0)
	if err != nil || len(hist) != 0 {
		t.Fatalf("missing file: hist=%v err=%v", hist, err)
	}
	raw := fmt.Sprintf("not json\n%s\n", mustJSON(t, entry(7, true)))
	if err := os.WriteFile(u.HistoryPath(), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	hist, err = u.History(20)
	if err != nil || len(hist) != 1 || hist[0].DurationMs != 7 {
		t.Fatalf("corrupt line not skipped: hist=%v err=%v", hist, err)
	}
	if strings.Contains(raw, `"success":true`) == false {
		t.Fatal("test fixture broken")
	}
}

func mustJSON(t *testing.T, e HistoryEntry) string {
	t.Helper()
	u := New(t.TempDir(), nil)
	if err := u.appendHistory(e); err != nil {
		t.Fatal(err)
	}
	lines, err := readHistoryLines(u.HistoryPath())
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines=%v err=%v", lines, err)
	}
	return lines[0]
}
