// Package repoinfo resolves Jujutsu workspace roots and shared repository
// storage paths on disk without invoking jj.
package repoinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FindWorkspaceRoot walks up from startPath until it finds the nearest
// directory containing a .jj directory and returns that workspace's canonical
// root path.
func FindWorkspaceRoot(startPath string) (string, error) {
	startPath = strings.TrimSpace(startPath)
	if startPath == "" {
		return "", fmt.Errorf("path must not be empty")
	}

	abs, err := filepath.Abs(startPath)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", startPath, err)
	}
	dir := abs
	if info, statErr := os.Stat(abs); statErr == nil {
		if resolved, symErr := filepath.EvalSymlinks(abs); symErr == nil {
			dir = resolved
		}
		if !info.IsDir() {
			dir = filepath.Dir(dir)
		}
	}

	for {
		info, statErr := os.Stat(filepath.Join(dir, ".jj"))
		if statErr == nil && info.IsDir() {
			resolved := filepath.Clean(dir)
			if sym, symErr := filepath.EvalSymlinks(resolved); symErr == nil {
				resolved = sym
			}
			return resolved, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("%q is not inside a jj workspace (missing .jj)", startPath)
}

// SharedRepoPath returns the canonical path to the shared jj repository
// storage referenced by workspaceRoot's .jj/repo entry. For the main
// workspace this is <workspaceRoot>/.jj/repo. For linked workspaces it is the
// resolved target of the .jj/repo pointer file.
func SharedRepoPath(workspaceRoot string) (string, error) {
	workspaceRoot = strings.TrimSpace(workspaceRoot)
	if workspaceRoot == "" {
		return "", fmt.Errorf("workspace root must not be empty")
	}
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root %q: %w", workspaceRoot, err)
	}
	if resolved, symErr := filepath.EvalSymlinks(absRoot); symErr == nil {
		absRoot = resolved
	}

	repoEntry := filepath.Join(absRoot, ".jj", "repo")
	info, err := os.Stat(repoEntry)
	if err != nil {
		return "", fmt.Errorf("inspect jj repo entry for %q: %w", workspaceRoot, err)
	}

	target := repoEntry
	if !info.IsDir() {
		data, readErr := os.ReadFile(repoEntry)
		if readErr != nil {
			return "", fmt.Errorf("read jj repo pointer for %q: %w", workspaceRoot, readErr)
		}
		target = strings.TrimSpace(string(data))
		if target == "" {
			return "", fmt.Errorf("jj repo pointer for %q is empty", workspaceRoot)
		}
		if !filepath.IsAbs(target) {
			// Linked workspace .jj/repo pointers are relative to the .jj
			// directory that contains the pointer file.
			target = filepath.Join(absRoot, ".jj", target)
		}
	}

	target = filepath.Clean(target)
	if resolved, symErr := filepath.EvalSymlinks(target); symErr == nil {
		target = resolved
	} else if targetAbs, absErr := filepath.Abs(target); absErr == nil {
		target = targetAbs
	}
	return target, nil
}
