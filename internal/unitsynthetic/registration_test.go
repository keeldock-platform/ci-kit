package unitsynthetic

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	provider "github.com/keeldock-platform/ci-kit/internal/github"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

func syntheticFixture(t *testing.T) (string, Context, provider.Registration) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal("fixture root")
	}
	write := func(name, raw string) {
		file := filepath.Join(root, name)
		if os.MkdirAll(filepath.Dir(file), 0o700) != nil ||
			os.WriteFile(file, []byte(raw), 0o600) != nil {
			t.Fatal("private fixture")
		}
	}
	write("sample/README.md", "synthetic")
	write(".kd-ci.json", `{"schema_version":1,"concern":"canary","kit_api":1,`+
		`"unit_roots":["sample"],"shared_units":"ci/units.json","local_policy":"developer-machine"}`)
	for _, name := range []string{"ci/setup.mjs", "ci/canary.mjs", "ci/scenario.json",
		"ci/unit-policy.test.mjs", "private-test-content.txt"} {
		write(name, "synthetic-only")
	}
	git := func(args ...string) string {
		command := exec.Command("git", append([]string{"-C", root}, args...)...)
		raw, err := command.Output()
		if err != nil {
			t.Fatal("local fixture Git")
		}
		return strings.TrimSpace(string(raw))
	}
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	current := Context{Repository: "keeldock-platform/platform-ci", Actor: "fixture-operator",
		Ref: "refs/heads/" + protocol.UnitCanaryRef, WorkflowID: "123",
		ControlSHA: strings.Repeat("c", 40), KitSHA: strings.Repeat("d", 40),
		SourceRepository: "example/synthetic-source", SourceRepositoryID: 1001, CallerRepositoryID: 1002,
		SourceMapSHA256: strings.Repeat("e", 64)}
	registration := provider.Registration{SchemaVersion: 1, KitAPI: 1,
		Concern: "canary", Source: provider.RegisteredRepository{
			Repository: current.SourceRepository, ID: current.SourceRepositoryID, TargetBranch: "main"},
		Caller: provider.RegisteredCaller{Repository: current.Repository, ID: 1002,
			WorkflowID: current.WorkflowID, WorkflowPath: ".github/workflows/source-ci.yml",
			Actor: current.Actor}, ControlSHA: current.ControlSHA, KitSHA: current.KitSHA,
		CapacityAvailable: true, Platforms: []string{"linux-debian"}, Slots: []string{"checks"},
		CompositionSHA256: strings.Repeat("f", 64), SourceMapSHA256: current.SourceMapSHA256,
		SigningPolicy: "ssh-v1"}
	raw, _ := json.Marshal(registration)
	write("ci/registration.json", string(raw))
	git("add", "ci/registration.json")
	git("-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "fixture authority")
	current.SourceSHA = git("rev-parse", "HEAD")
	current.BaseSHA = current.SourceSHA
	return root, current, registration
}

func TestSyntheticRegistrationBindsRealTreeAndSeparateExactRef(t *testing.T) {
	root, current, _ := syntheticFixture(t)
	if Verify(context.Background(), root, current) != nil {
		t.Fatal("complete synthetic-only source contract refused")
	}
	for _, mutate := range []func(*Context){
		func(c *Context) { c.Ref = "refs/heads/main" },
		func(c *Context) { c.Ref = "refs/heads/experiment/ci-other" },
		func(c *Context) { c.SourceRepositoryID++ },
		func(c *Context) { c.CallerRepositoryID++ },
		func(c *Context) { c.ControlSHA = strings.Repeat("a", 40) },
		func(c *Context) { c.Actor = "another-actor" },
		func(c *Context) { c.KitSHA = strings.Repeat("a", 40) },
	} {
		wrong := current
		mutate(&wrong)
		if Verify(context.Background(), root, wrong) == nil {
			t.Fatal("mismatched source/caller/ref authority accepted")
		}
	}
}

func TestProductionConcernOrQualifiedSyntheticAuthorityCannotBeRegistered(t *testing.T) {
	_, current, registered := syntheticFixture(t)
	for _, mutate := range []func(*provider.Registration){
		func(r *provider.Registration) { r.Concern = "core" },
		func(r *provider.Registration) { r.Qualified = true },
		func(r *provider.Registration) { r.Caller.WorkflowPath = ".github/workflows/dispatch.yml" },
	} {
		wrong := registered
		mutate(&wrong)
		if Validate(wrong, current) == nil {
			t.Fatal("production or other workflow granted synthetic registration")
		}
	}
}
