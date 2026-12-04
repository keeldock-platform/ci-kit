package unitexecution

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNativePrivateDirectoryAndTree(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	request := DirectoryRequest{Path: filepath.Join(parent, "private")}
	if _, err = PrivateDirectory(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(request.Path, "file")
	if err = os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = PrivateTree(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if _, err = PrivateDirectory(context.Background(), request); err == nil {
		t.Fatal("existing directory accepted")
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(file, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err = PrivateTree(context.Background(), request); err == nil {
			t.Fatal("broad file accepted")
		}
	}
}

func TestPrivateDirectoryRejectsRelativeAndSymlinkParent(t *testing.T) {
	if _, err := PrivateDirectory(context.Background(), DirectoryRequest{Path: "relative"}); err == nil {
		t.Fatal("relative path accepted")
	}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err = os.Symlink(parent, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlink privilege unavailable")
		}
		t.Fatal(err)
	}
	if _, err = PrivateDirectory(context.Background(),
		DirectoryRequest{Path: filepath.Join(link, "private")}); err == nil {
		t.Fatal("symlink parent accepted")
	}
}
