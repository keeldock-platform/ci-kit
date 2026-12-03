package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestClosedOperationsDoNotWriteOnInvalidInput(t *testing.T) {
	directory := t.TempDir()
	input, output := filepath.Join(directory, "input"), filepath.Join(directory, "output")
	if os.WriteFile(input, []byte(`{"private":"synthetic"}`), 0o600) != nil {
		t.Fatal("fixture")
	}
	for _, args := range [][]string{nil, {"arbitrary", input, output},
		{"plan", "relative", output}, {"plan", input, output}, {"result", input, output}} {
		if execute(context.Background(), args) == nil {
			t.Fatal("invalid operation accepted")
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatal("invalid input produced output")
		}
	}
}
