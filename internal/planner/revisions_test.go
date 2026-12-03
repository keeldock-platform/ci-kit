package planner

import (
	"context"
	"os/exec"
	"testing"
)

func TestRevisionSnapshot(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "alpha/src/one.ts", []byte("export const one = 1;"))
	gitFixture(t, root, "init", "--quiet")
	gitFixture(t, root, "add", "alpha/src/one.ts")
	gitFixture(t, root, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "Create synthetic snapshot")
	sha := gitFixture(t, root, "rev-parse", "HEAD")
	gitPath, _ := exec.LookPath("git")
	ctx := context.WithValue(context.Background(), toolRegistryKey{}, map[string]string{"git": gitPath})
	raw, err := git(ctx, root, "ls-tree", "-r", "-z", sha)
	if err != nil {
		t.Fatal("census command", err)
	}
	snapshot, cleanup, err := newAnalysisWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	objects, err := snapshotCensus(snapshot, raw)
	if err != nil {
		t.Fatal("census", err)
	}
	archive, err := git(ctx, root, "archive", "--format=tar", sha,
		"--", ":(literal)alpha/src/one.ts")
	if err != nil {
		t.Fatal("archive command", err)
	}
	if err = unpackSnapshot(snapshot, archive, objects); err != nil {
		t.Fatalf("unpack %v; length %d; objects %#v", err, len(archive), objects)
	}
	if err = snapshotContent(ctx, root, sha, snapshot, objects); err != nil {
		t.Fatal("content", err)
	}
}
