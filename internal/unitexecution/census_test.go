package unitexecution

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassificationRequiresActualCompleteCanonicalCensus(t *testing.T) {
	request := sourceFixture(t, "--unit-route")
	observed, err := Census(context.Background(), request)
	if err != nil || observed.Kind != "work" || !observed.PathsVerified || !observed.HistoryComplete {
		t.Fatal("complete canonical census refused")
	}
	root := request.Sources["sample"].Root
	if os.WriteFile(filepath.Join(root, "unowned.txt"), []byte("synthetic"), 0o600) != nil {
		t.Fatal("unowned fixture")
	}
	for _, args := range [][]string{{"add", "unowned.txt"}, {"-c", "user.name=fixture",
		"-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false",
		"commit", "-qm", "unowned"}} {
		if exec.Command("git", append([]string{"-C", root}, args...)...).Run() != nil {
			t.Fatal("private local fixture revision")
		}
	}
	raw, _ := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	request.SourceSHA = strings.TrimSpace(string(raw))
	source := request.Sources["sample"]
	source.SHA = request.SourceSHA
	request.Sources["sample"] = source
	if _, err = Census(context.Background(), request); err == nil {
		t.Fatal("unowned tracked input granted classification")
	}
	if _, err = Census(context.Background(), sourceFixture(t)); err == nil {
		t.Fatal("legacy fixture without whole-tree ownership granted classification")
	}
}
