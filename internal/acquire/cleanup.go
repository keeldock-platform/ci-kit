package acquire

import (
	"os"
	"time"

	"github.com/keeldock-platform/ci-kit/internal/process"
)

// CleanupMetrics contains fixed phase codes and bounded observations, never paths.
type CleanupMetrics struct {
	Phase                       string
	Elapsed                     time.Duration
	Entries, Files, Dirs, Links uint64
	Other                       uint64
	Capped, SampleError         bool
}

// CloseWithMetrics preserves Close's owned-root checks and terminal deletion owner.
func (c *Checkout) CloseWithMetrics(observe func(CleanupMetrics)) error {
	return c.closeWithMetrics(observe, os.RemoveAll)
}

func (c *Checkout) closeWithMetrics(observe func(CleanupMetrics), remove func(string) error) error {
	started := time.Now()
	metrics := CleanupMetrics{}
	emit := func(phase string) {
		metrics.Phase, metrics.Elapsed = phase, time.Since(started)
		if observe != nil {
			observe(metrics)
		}
	}
	emit("VALIDATE_START")
	if c == nil || c.Root == "" && c.ownedRoot == "" {
		emit("NOOP")
		return nil
	}
	if c.ownedRoot == "" || c.Root != c.ownedRoot {
		emit("VALIDATE_FAILED")
		return ErrRefused
	}
	if _, err := process.SafePath(c.Root, "."); err != nil {
		emit("VALIDATE_FAILED")
		return ErrRefused
	}
	emit("VALIDATE_COMPLETE")
	if observe != nil {
		emit("SAMPLE_START")
		metrics = sampleCleanup(c.Root)
		emit("SAMPLE_COMPLETE")
	}
	emit("REMOVE_START")
	if err := remove(c.Root); err != nil {
		emit("REMOVE_FAILED")
		return ErrRefused
	}
	emit("REMOVE_COMPLETE")
	c.Root, c.ownedRoot, c.Sources = "", "", nil
	emit("RELEASE_COMPLETE")
	return nil
}
