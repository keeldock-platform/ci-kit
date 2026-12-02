package acquire

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func cleanupFixture(t *testing.T) *Checkout {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "directory/second"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return &Checkout{Root: root, ownedRoot: root, Sources: map[string]string{"fixture": root}}
}

func TestCleanupMetricsRetainActualDeletionAndNoPathFields(t *testing.T) {
	c := cleanupFixture(t)
	root := c.Root
	var events []CleanupMetrics
	observe := func(event CleanupMetrics) { events = append(events, event) }
	if err := c.CloseWithMetrics(observe); err != nil {
		t.Fatal(err)
	}
	want := []string{"VALIDATE_START", "VALIDATE_COMPLETE", "SAMPLE_START", "SAMPLE_COMPLETE",
		"REMOVE_START", "REMOVE_COMPLETE", "RELEASE_COMPLETE"}
	var phases []string
	var elapsed time.Duration
	for _, event := range events {
		phases = append(phases, event.Phase)
		if event.Elapsed < elapsed || event.Entries > cleanupSampleLimit {
			t.Fatal("invalid bounded metrics")
		}
		elapsed = event.Elapsed
	}
	last := events[len(events)-1]
	if !reflect.DeepEqual(phases, want) || last.Entries != 3 || last.Files != 2 || last.Dirs != 1 {
		t.Fatal("wrong cleanup phases or counts")
	}
	data, err := json.Marshal(events)
	if err != nil || strings.Contains(string(data), root) || strings.Contains(string(data), "second") {
		t.Fatal("path or fixture name leaked")
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("tree not deleted")
	}
	if c.Root != "" || c.ownedRoot != "" || c.Sources != nil || c.Close() != nil {
		t.Fatal("ownership not retired idempotently")
	}
}

func TestCleanupMetricsCannotBypassRootAdmissionOrClaimFailedRemoval(t *testing.T) {
	c := cleanupFixture(t)
	original := c.ownedRoot
	c.ownedRoot = filepath.Join(original, "other")
	called := false
	remove := func(string) error { called = true; return os.ErrPermission }
	if c.closeWithMetrics(nil, remove) == nil || called {
		t.Fatal("ownership guard bypassed")
	}
	c.ownedRoot = original
	var phases []string
	observe := func(event CleanupMetrics) { phases = append(phases, event.Phase) }
	err := c.closeWithMetrics(observe, remove)
	if err == nil || !called || phases[len(phases)-1] != "REMOVE_FAILED" || c.Root != original {
		t.Fatal("failed deletion claimed release")
	}
	if c.Close() != nil {
		t.Fatal("owned retry failed")
	}
}

func TestCleanupReleaseWaitsForRealRemovalCompletion(t *testing.T) {
	c := cleanupFixture(t)
	started, allow, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var phases []string
	go func() {
		done <- c.closeWithMetrics(func(event CleanupMetrics) { phases = append(phases, event.Phase) },
			func(root string) error { close(started); <-allow; return os.RemoveAll(root) })
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(allow)
		t.Fatal("removal did not start")
	}
	if phases[len(phases)-1] != "REMOVE_START" || c.Root == "" {
		close(allow)
		t.Fatal("early release")
	}
	close(allow)
	select {
	case err := <-done:
		if err != nil || c.Root != "" {
			t.Fatal("real removal did not release")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real removal did not finish")
	}
}

type cleanupEntry struct{ mode fs.FileMode }

func (e cleanupEntry) Name() string               { return "synthetic" }
func (e cleanupEntry) IsDir() bool                { return e.mode.IsDir() }
func (e cleanupEntry) Type() fs.FileMode          { return e.mode }
func (e cleanupEntry) Info() (fs.FileInfo, error) { return nil, errors.New("unused") }

func TestCleanupSampleDoesNotTraverseLinksAndCapsWork(t *testing.T) {
	stats := CleanupMetrics{}
	if recordCleanupEntry(cleanupEntry{os.ModeSymlink | os.ModeDir}, &stats) || stats.Links != 1 {
		t.Fatal("directory link followed")
	}
	c := cleanupFixture(t)
	defer c.Close()
	directory, err := os.Open(c.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	stats = CleanupMetrics{Entries: cleanupSampleLimit - 1, Files: cleanupSampleLimit - 1}
	var pending []string
	readCleanupEntries(directory, c.Root, &pending, &stats, time.Now().Add(time.Minute))
	if !stats.Capped || stats.Entries != cleanupSampleLimit || stats.SampleError {
		t.Fatal("sample work bound exceeded")
	}
}
