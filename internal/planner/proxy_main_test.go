//go:build !windows

package planner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets a copy of the test binary stand in for a multi-call tool such as rustup:
// run as "cargo" it forwards to the real cargo named by a file beside it; run under any
// other tool name it fails fast, as the real proxy does when it cannot place the tool.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "cargo":
		os.Exit(forwardToRealCargo())
	case "rustup":
		os.Stderr.WriteString("multi-call fixture ran as rustup, not cargo\n")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func forwardToRealCargo() int {
	self, e := os.Executable()
	if e != nil {
		return 97
	}
	if self, e = filepath.EvalSymlinks(self); e != nil {
		return 97
	}
	realPath, e := os.ReadFile(self + ".real")
	if e != nil {
		return 98
	}
	cmd := exec.Command(strings.TrimSpace(string(realPath)), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env = os.Stdin, os.Stdout, os.Stderr, os.Environ()
	if e = cmd.Run(); e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			return exit.ExitCode()
		}
		return 99
	}
	return 0
}
