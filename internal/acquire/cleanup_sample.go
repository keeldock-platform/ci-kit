package acquire

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const cleanupSampleLimit = 16384

// sampleCleanup reads bounded batches without following directory symlinks.
func sampleCleanup(root string) CleanupMetrics {
	stats := CleanupMetrics{}
	deadline := time.Now().Add(time.Second)
	pending := []string{root}
	for len(pending) > 0 {
		if stats.Entries >= cleanupSampleLimit || !time.Now().Before(deadline) {
			stats.Capped = true
			break
		}
		path := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		directory, err := os.Open(path)
		if err != nil {
			stats.SampleError = true
			continue
		}
		readCleanupEntries(directory, path, &pending, &stats, deadline)
		if directory.Close() != nil {
			stats.SampleError = true
		}
		if stats.Capped {
			break
		}
	}
	return stats
}

func readCleanupEntries(
	directory *os.File, path string, pending *[]string, stats *CleanupMetrics, deadline time.Time,
) {
	for {
		if stats.Entries >= cleanupSampleLimit || !time.Now().Before(deadline) {
			stats.Capped = true
			return
		}
		remaining := cleanupSampleLimit - int(stats.Entries)
		entries, err := directory.ReadDir(min(256, remaining))
		for _, entry := range entries {
			if recordCleanupEntry(entry, stats) {
				*pending = append(*pending, filepath.Join(path, entry.Name()))
			}
		}
		if err != nil {
			stats.SampleError = stats.SampleError || err != io.EOF
			return
		}
	}
}

func recordCleanupEntry(entry fs.DirEntry, stats *CleanupMetrics) bool {
	stats.Entries++
	switch {
	case entry.Type()&os.ModeSymlink != 0:
		stats.Links++
	case entry.IsDir():
		stats.Dirs++
		return true
	case entry.Type().IsRegular():
		stats.Files++
	default:
		stats.Other++
	}
	return false
}
