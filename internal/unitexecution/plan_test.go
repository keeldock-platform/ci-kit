package unitexecution

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	provider "github.com/keeldock-platform/ci-kit/internal/github"
)

func sourceFixture(t *testing.T, options ...string) PlanRequest {
	t.Helper()
	root := filepath.Join(t.TempDir(), "source")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("existing Node required")
	}
	fixture := "../../fixtures/synthetic/materialize.mjs"
	if len(options) == 1 && options[0] == "--unit-route" {
		fixture = "../../fixtures/synthetic/unit-route.mjs"
	}
	arguments := []string{fixture, root, "success"}
	if err = exec.Command(node, arguments...).Run(); err != nil {
		t.Fatal("synthetic materialization")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal("physical source root")
	}
	for _, argv := range [][]string{{"init", "-q"}, {"add", "."},
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "-qm", "fixture"}} {
		command := exec.Command("git", append([]string{"-C", root}, argv...)...)
		if err := command.Run(); err != nil {
			t.Fatal("synthetic Git fixture")
		}
	}
	raw, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal("synthetic revision")
	}
	sha := strings.TrimSpace(string(raw))
	git, err := provider.TrustedExecutable("git", root)
	if err != nil {
		t.Fatal("trusted Git")
	}
	return PlanRequest{Sources: map[string]catalog.CompositionSource{"sample": {Root: root, SHA: sha}},
		RootAlias: "sample", SourceSHA: sha, BaseSHA: sha, Executables: map[string]string{"git": git}}
}

func TestIndependentCanonicalSnapshotsHaveEqualPlans(t *testing.T) {
	request := sourceFixture(t)
	first, err := FullSnapshot(context.Background(), request)
	if err != nil {
		t.Fatal("first canonical full snapshot")
	}
	second, err := FullSnapshot(context.Background(), request)
	if err != nil {
		t.Fatal("second canonical full snapshot")
	}
	a, _ := json.Marshal(first.Plan)
	b, _ := json.Marshal(second.Plan)
	if string(a) != string(b) || len(first.Plan.Selected) != 39 {
		t.Fatal("independent plan reconstruction changed")
	}
}

func TestCanonicalPlanDoesNotBindAnExecutorCheckoutPath(t *testing.T) {
	task := sourceFixture(t)
	first, err := FullSnapshot(context.Background(), task)
	if err != nil {
		t.Fatal("first snapshot")
	}
	destination := filepath.Join(t.TempDir(), "second-source")
	if err = exec.Command(task.Executables["git"], "clone", "--quiet", "--no-hardlinks",
		task.Sources["sample"].Root, destination).Run(); err != nil {
		t.Fatal("local exact-SHA fixture clone")
	}
	destination, err = filepath.EvalSymlinks(destination)
	if err != nil {
		t.Fatal("physical clone root")
	}
	task.Sources["sample"] = catalog.CompositionSource{Root: destination, SHA: task.SourceSHA}
	second, err := FullSnapshot(context.Background(), task)
	if err != nil {
		t.Fatal("executor snapshot")
	}
	a, _ := json.Marshal(first.Plan)
	b, _ := json.Marshal(second.Plan)
	if string(a) != string(b) {
		t.Fatal("private plan digest depends on per-job checkout location")
	}
	if first.Origins["rust"] == second.Origins["rust"] {
		t.Fatal("fixture did not change physical source custody")
	}
}

func TestDirtyIgnoredMissingBaseOrWrongSourceRefuse(t *testing.T) {
	request := sourceFixture(t)
	baseline := request.SourceSHA
	for _, mutate := range []func(){
		func() { request.SourceSHA = strings.Repeat("a", 40) },
		func() { request.SourceSHA = baseline; request.BaseSHA = strings.Repeat("b", 40) },
		func() {
			request.BaseSHA = baseline
			_ = os.WriteFile(filepath.Join(request.Sources["sample"].Root, "untracked"), []byte("x"), 0o600)
		},
	} {
		mutate()
		if _, err := FullSnapshot(context.Background(), request); err == nil {
			t.Fatal("unbound or dirty source accepted")
		}
	}
}
