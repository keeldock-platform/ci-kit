package process

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func argv0Seen(t *testing.T, s Spec) string {
	t.Helper()
	r, e := Run(context.Background(), s)
	if e != nil || r.ExitCode != 0 || !r.CleanupComplete {
		t.Fatalf("argv0 fixture failed: %#v %v", r, e)
	}
	got, e := os.ReadFile(r.StdoutPath)
	if e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(string(got))
}

func TestChildSeesRequestedToolNameAsArgv0(t *testing.T) {
	s := fixtureSpec(t, "argv0")
	s.Arg0 = "cargo"
	if got := argv0Seen(t, s); got != "cargo" {
		t.Fatalf("child argv[0] base %q; want cargo", got)
	}
}

func TestChildKeepsExecutableNameWithoutRequestedName(t *testing.T) {
	s := fixtureSpec(t, "argv0")
	want := filepath.Base(s.Argv[0])
	if got := argv0Seen(t, s); got != want {
		t.Fatalf("child argv[0] base %q; want %q", got, want)
	}
}

func TestRequestedToolNameCannotCarryPathOrInterpreter(t *testing.T) {
	for _, name := range []string{".", "..", "../cargo", "a/b", `a\b`, "cargo\x00", "sh", "bash", "cmd", "pwsh"} {
		s := fixtureSpec(t, "argv0")
		s.Arg0 = name
		r, e := Run(context.Background(), s)
		if !errors.Is(e, ErrInvalid) || r.ExitCode != -1 {
			t.Fatalf("name %q accepted: %#v %v", name, r, e)
		}
	}
}

func TestPlainToolNameIsAccepted(t *testing.T) {
	s := fixtureSpec(t, "argv0")
	for _, name := range []string{"cargo", "rustc", "git", "node", "ast-grep"} {
		s.Arg0 = name
		if e := validateArg0(s); e != nil {
			t.Fatalf("plain tool name %q refused: %v", name, e)
		}
	}
}
