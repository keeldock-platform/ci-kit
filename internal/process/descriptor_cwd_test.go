package process

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDescriptorCwdTable(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{".", ".", true},
		{"crates/report", filepath.Join("crates", "report"), true},
		{"a/b/c", filepath.Join("a", "b", "c"), true},
		{"", "", false},
		{"..", "", false},
		{"a/../b", "", false},
		{"../a", "", false},
		{"/abs", "", false},
		{`a\b`, "", false},
		{`C:\x`, "", false},
		{"C:/x", "", false},
	}
	for _, c := range cases {
		got, err := DescriptorCwd(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("DescriptorCwd(%q) = %q, %v; want %q ok=%v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestDescriptorCwdFeedsSafePath(t *testing.T) {
	root := t.TempDir()
	if r, e := filepath.EvalSymlinks(root); e == nil {
		root = r
	}
	if os.MkdirAll(filepath.Join(root, "crates", "report"), 0o700) != nil {
		t.Fatal("mkdir")
	}
	native, err := DescriptorCwd("crates/report")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SafePath(root, native); err != nil {
		t.Fatalf("converted cwd refused: %v", err)
	}
	if runtime.GOOS == "windows" {
		if _, err := SafePath(root, "crates/report"); err == nil {
			t.Fatal("raw slash cwd must fail SafePath on Windows before conversion")
		}
	}
}
