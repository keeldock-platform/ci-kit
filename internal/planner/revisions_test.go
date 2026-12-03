package planner

import (
	"archive/tar"
	"bytes"
	"context"
	"os/exec"
	"strings"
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
	ctx := context.WithValue(context.Background(), toolRegistryKey{},
		map[string]string{"git": gitPath})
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
	if err = snapshotContent(ctx, root, sha, snapshot, objects); err != nil {
		t.Fatal("content", err)
	}
}

func TestSnapshotCensusRejectsLinksEscapesAndExcessRecords(t *testing.T) {
	for _, raw := range []string{
		"120000 blob " + strings.Repeat("a", 40) + "\talpha/link\x00",
		"100644 blob " + strings.Repeat("a", 40) + "\t../escape\x00",
		"160000 commit " + strings.Repeat("a", 40) + "\talpha/module\x00",
		strings.Repeat("\x00", 100001),
	} {
		root, cleanup, err := newAnalysisWorkspace()
		if err != nil {
			t.Fatal(err)
		}
		_, err = snapshotCensus(root, []byte(raw))
		cleanup()
		if err == nil {
			t.Fatal("unsafe or excessive census accepted")
		}
	}
}

func TestSnapshotArchiveRejectsOversizedAndAlteredInputs(t *testing.T) {
	for _, size := range []int64{1, (1 << 20) + 1} {
		var data bytes.Buffer
		writer := tar.NewWriter(&data)
		if err := writer.WriteHeader(&tar.Header{Name: "alpha/one.ts", Size: size,
			Mode: 0600, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if size == 1 {
			_, _ = writer.Write([]byte("x"))
			_ = writer.Close()
		}
		root, cleanup, err := newAnalysisWorkspace()
		if err != nil {
			t.Fatal(err)
		}
		err = unpackSnapshot(root, data.Bytes(),
			map[string]string{"alpha/one.ts": strings.Repeat("a", 40)})
		cleanup()
		if err == nil {
			t.Fatal("altered or oversized graph content accepted")
		}
	}
}
