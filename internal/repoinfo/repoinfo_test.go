package repoinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindWorkspaceRootAndSharedRepoPath(t *testing.T) {
	root := t.TempDir()
	mainDir := filepath.Join(root, "main")
	sideDir := filepath.Join(root, "side")

	if err := os.MkdirAll(filepath.Join(mainDir, ".jj", "repo"), 0o755); err != nil {
		t.Fatalf("mkdir main repo: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sideDir, ".jj"), 0o755); err != nil {
		t.Fatalf("mkdir side workspace: %v", err)
	}
	// Linked workspace .jj/repo pointer is relative to the .jj directory.
	if err := os.WriteFile(filepath.Join(sideDir, ".jj", "repo"), []byte("../../main/.jj/repo\n"), 0o644); err != nil {
		t.Fatalf("write side repo pointer: %v", err)
	}

	foundMain, err := FindWorkspaceRoot(filepath.Join(mainDir, "pkg", "file.go"))
	if err != nil {
		t.Fatalf("FindWorkspaceRoot(main file): %v", err)
	}
	wantMain, err := filepath.EvalSymlinks(mainDir)
	if err != nil {
		wantMain = mainDir
	}
	if foundMain != wantMain {
		t.Fatalf("FindWorkspaceRoot(main file) = %q, want %q", foundMain, wantMain)
	}

	foundSide, err := FindWorkspaceRoot(filepath.Join(sideDir, "pkg", "missing.go"))
	if err != nil {
		t.Fatalf("FindWorkspaceRoot(side file): %v", err)
	}
	wantSide, err := filepath.EvalSymlinks(sideDir)
	if err != nil {
		wantSide = sideDir
	}
	if foundSide != wantSide {
		t.Fatalf("FindWorkspaceRoot(side file) = %q, want %q", foundSide, wantSide)
	}

	mainShared, err := SharedRepoPath(mainDir)
	if err != nil {
		t.Fatalf("SharedRepoPath(main): %v", err)
	}
	wantShared, err := filepath.EvalSymlinks(filepath.Join(mainDir, ".jj", "repo"))
	if err != nil {
		wantShared = filepath.Join(mainDir, ".jj", "repo")
	}
	if mainShared != wantShared {
		t.Fatalf("SharedRepoPath(main) = %q, want %q", mainShared, wantShared)
	}
	sideShared, err := SharedRepoPath(sideDir)
	if err != nil {
		t.Fatalf("SharedRepoPath(side): %v", err)
	}
	if sideShared != mainShared {
		t.Fatalf("SharedRepoPath(side) = %q, want shared %q", sideShared, mainShared)
	}

	if _, err := FindWorkspaceRoot(filepath.Join(root, "not-a-repo")); err == nil {
		t.Fatal("FindWorkspaceRoot(not-a-repo) succeeded, want error")
	}
}
