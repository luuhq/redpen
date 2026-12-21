package jj

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func jjBinary(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("REDPEN_JJ_BIN")
	if strings.TrimSpace(bin) == "" {
		bin = "jj"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		t.Skipf("jj binary not available: %v", err)
	}
	return path
}

func runJJ(t *testing.T, bin, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jj %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create parent directory for %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func summaryByPath(files []FileSummary) map[string]FileSummary {
	m := make(map[string]FileSummary, len(files))
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func diffFileKey(f DiffFile) string {
	if f.NewPath != "" {
		return f.NewPath
	}
	return f.OldPath
}

func diffFilesByPath(files []DiffFile) map[string]DiffFile {
	m := make(map[string]DiffFile, len(files))
	for _, f := range files {
		m[diffFileKey(f)] = f
	}
	return m
}

func setupWriteRepo(t *testing.T, bin string) string {
	t.Helper()
	dir := t.TempDir()
	runJJ(t, bin, "", "git", "init", dir)
	runJJ(t, bin, dir, "config", "set", "--repo", "user.name", "Redpen Test")
	runJJ(t, bin, dir, "config", "set", "--repo", "user.email", "redpen@example.com")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git binary not available: %v", err)
	}
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func hasString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func TestBookmarksIntegration(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)
	dir := setupWriteRepo(t, bin)

	writeTestFile(t, dir, "a.txt", "one\n")
	runJJ(t, bin, dir, "describe", "-m", "first")
	runJJ(t, bin, dir, "new", "-m", "second")
	writeTestFile(t, dir, "b.txt", "two\n")
	runJJ(t, bin, dir, "describe", "-m", "second")

	allCommits, err := client.Log(ctx, dir, "all()", 10)
	if err != nil {
		t.Fatalf("load commits: %v", err)
	}
	var first Commit
	foundFirst := false
	for _, commit := range allCommits {
		if strings.TrimSpace(commit.Description) == "first" {
			first = commit
			foundFirst = true
			break
		}
	}
	if !foundFirst {
		t.Fatalf("first commit not found: %+v", allCommits)
	}
	secondCommits, err := client.Log(ctx, dir, "@", 1)
	if err != nil || len(secondCommits) != 1 {
		t.Fatalf("load second commit: %v (len=%d)", err, len(secondCommits))
	}
	second := secondCommits[0]

	out, err := client.SetBookmark(ctx, dir, "feature", second.ChangeID, false)
	if err != nil {
		t.Fatalf("SetBookmark(feature, second): %v", err)
	}
	if !strings.Contains(out, "feature") {
		t.Errorf("SetBookmark output = %q, want it to mention bookmark", out)
	}
	got, err := client.Log(ctx, dir, second.ChangeID, 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("Log(second): %v (len=%d)", err, len(got))
	}
	if !hasString(got[0].Bookmarks, "feature") {
		t.Fatalf("second bookmarks = %v, want feature", got[0].Bookmarks)
	}

	// Move the bookmark backwards onto the parent commit.
	if _, err := client.SetBookmark(ctx, dir, "feature", first.ChangeID, true); err != nil {
		t.Fatalf("SetBookmark(feature, first, allowBackwards): %v", err)
	}
	firstAfter, err := client.Log(ctx, dir, first.ChangeID, 1)
	if err != nil || len(firstAfter) != 1 {
		t.Fatalf("Log(first): %v (len=%d)", err, len(firstAfter))
	}
	if !hasString(firstAfter[0].Bookmarks, "feature") {
		t.Fatalf("first bookmarks = %v, want feature", firstAfter[0].Bookmarks)
	}
	secondAfter, err := client.Log(ctx, dir, second.ChangeID, 1)
	if err != nil || len(secondAfter) != 1 {
		t.Fatalf("Log(second after move): %v (len=%d)", err, len(secondAfter))
	}
	if hasString(secondAfter[0].Bookmarks, "feature") {
		t.Fatalf("second still has feature bookmark after backward move: %v", secondAfter[0].Bookmarks)
	}

	if _, err := client.DeleteBookmark(ctx, dir, "feature"); err != nil {
		t.Fatalf("DeleteBookmark(feature): %v", err)
	}
	firstDeleted, err := client.Log(ctx, dir, first.ChangeID, 1)
	if err != nil || len(firstDeleted) != 1 {
		t.Fatalf("Log(first after delete): %v (len=%d)", err, len(firstDeleted))
	}
	if hasString(firstDeleted[0].Bookmarks, "feature") {
		t.Fatalf("first still has feature bookmark after delete: %v", firstDeleted[0].Bookmarks)
	}

	// Validation avoids invoking jj with unsafe arguments.
	if _, err := client.SetBookmark(ctx, dir, "", "@", false); err == nil {
		t.Error("SetBookmark accepted empty name")
	}
	if _, err := client.SetBookmark(ctx, dir, "bad name", "@", false); err == nil {
		t.Error("SetBookmark accepted name with whitespace")
	}
	if _, err := client.SetBookmark(ctx, dir, "-bad", "@", false); err == nil {
		t.Error("SetBookmark accepted name starting with '-'")
	}
	if _, err := client.SetBookmark(ctx, dir, "ok", "-bad", false); err == nil {
		t.Error("SetBookmark accepted revision starting with '-'")
	}
	if _, err := client.DeleteBookmark(ctx, dir, ""); err == nil {
		t.Error("DeleteBookmark accepted empty name")
	}
}

func TestSquashIntegration(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)
	dir := setupWriteRepo(t, bin)

	writeTestFile(t, dir, "a.txt", "one\n")
	runJJ(t, bin, dir, "describe", "-m", "parent")
	runJJ(t, bin, dir, "new", "-m", "child")
	writeTestFile(t, dir, "b.txt", "two\n")
	runJJ(t, bin, dir, "describe", "-m", "child")

	childCommits, err := client.Log(ctx, dir, "@", 1)
	if err != nil || len(childCommits) != 1 {
		t.Fatalf("load child commit: %v (len=%d)", err, len(childCommits))
	}
	child := childCommits[0]

	// Empty message must use --use-destination-message and never open an editor.
	out, err := client.Squash(ctx, dir, child.ChangeID, "", "")
	if err != nil {
		t.Fatalf("Squash(child): %v", err)
	}
	_ = out

	commits, err := client.Log(ctx, dir, "all()", 10)
	if err != nil {
		t.Fatalf("Log(all()): %v", err)
	}
	var parent Commit
	found := false
	for _, commit := range commits {
		if strings.Contains(commit.Description, "parent") {
			parent = commit
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("parent commit not found after squash: %+v", commits)
	}
	_, files, err := client.CommitInfo(ctx, dir, parent.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(parent): %v", err)
	}
	summary := summaryByPath(files)
	if _, ok := summary["a.txt"]; !ok {
		t.Errorf("parent diff missing a.txt after squash: %+v", files)
	}
	if _, ok := summary["b.txt"]; !ok {
		t.Errorf("parent diff missing b.txt after squash: %+v", files)
	}
	content, err := os.ReadFile(filepath.Join(dir, "b.txt"))
	if err != nil || string(content) != "two\n" {
		t.Errorf("b.txt after squash = %q, err=%v, want squashed content", content, err)
	}

	if _, err := client.Squash(ctx, dir, "-bad", "", ""); err == nil {
		t.Error("Squash accepted revision starting with '-'")
	}
	if _, err := client.Squash(ctx, dir, "@", "--bad", ""); err == nil {
		t.Error("Squash accepted into starting with '-'")
	}
}

func TestDescribeIntegration(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)
	dir := setupWriteRepo(t, bin)

	writeTestFile(t, dir, "a.txt", "one\n")
	runJJ(t, bin, dir, "describe", "-m", "Old title\n\nBody paragraph")
	if _, err := client.SetCommitTitle(ctx, dir, "@", "  New title  "); err != nil {
		t.Fatalf("SetCommitTitle: %v", err)
	}
	commits, err := client.Log(ctx, dir, "@", 1)
	if err != nil || len(commits) != 1 {
		t.Fatalf("Log(@) after SetCommitTitle: %v (len=%d)", err, len(commits))
	}
	desc := commits[0].Description
	if !strings.Contains(desc, "New title") || strings.Contains(desc, "Old title") {
		t.Errorf("description after SetCommitTitle = %q, want new title", desc)
	}
	if !strings.Contains(desc, "Body paragraph") {
		t.Errorf("description body was not preserved: %q", desc)
	}

	// Setting a title on a commit with no description works.
	runJJ(t, bin, dir, "new", "-m", "")
	if _, err := client.SetCommitTitle(ctx, dir, "@", "Fresh title"); err != nil {
		t.Fatalf("SetCommitTitle on empty description: %v", err)
	}
	commits, err = client.Log(ctx, dir, "@", 1)
	if err != nil || len(commits) != 1 {
		t.Fatalf("Log(@) after empty-title update: %v (len=%d)", err, len(commits))
	}
	if strings.TrimSpace(commits[0].Description) != "Fresh title" {
		t.Errorf("description = %q, want Fresh title", commits[0].Description)
	}

	// Full description replacement still works.
	if _, err := client.Describe(ctx, dir, "@", "Replaced title\n\nReplaced body"); err != nil {
		t.Fatalf("Describe: %v", err)
	}
	commits, err = client.Log(ctx, dir, "@", 1)
	if err != nil || len(commits) != 1 {
		t.Fatalf("Log(@) after Describe: %v (len=%d)", err, len(commits))
	}
	if !strings.Contains(commits[0].Description, "Replaced title") ||
		!strings.Contains(commits[0].Description, "Replaced body") {
		t.Errorf("description after Describe = %q", commits[0].Description)
	}

	if _, err := client.SetCommitTitle(ctx, dir, "@", "   "); err == nil {
		t.Error("SetCommitTitle accepted empty title")
	}
	if _, err := client.SetCommitTitle(ctx, dir, "@", "two\nlines"); err == nil {
		t.Error("SetCommitTitle accepted multiline title")
	}
	if _, err := client.SetCommitTitle(ctx, dir, "-bad", "title"); err == nil {
		t.Error("SetCommitTitle accepted revision starting with '-'")
	}
	if _, err := client.Describe(ctx, dir, "-bad", "message"); err == nil {
		t.Error("Describe accepted revision starting with '-'")
	}
}

func TestGitIntegration(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)
	dir := setupWriteRepo(t, bin)
	bare := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, "", "init", "--bare", "--initial-branch=main", bare)
	runJJ(t, bin, dir, "git", "remote", "add", "origin", bare)

	writeTestFile(t, dir, "a.txt", "one\n")
	runJJ(t, bin, dir, "describe", "-m", "first")
	firstCommits, err := client.Log(ctx, dir, "@", 1)
	if err != nil || len(firstCommits) != 1 {
		t.Fatalf("load first commit: %v (len=%d)", err, len(firstCommits))
	}
	first := firstCommits[0]
	// Pushing by change ID must not create jj's generated push-* bookmark.
	if _, err := client.GitPush(ctx, dir, "", first.ChangeID, "origin", true); err == nil {
		t.Fatal("GitPush without a bookmark succeeded, want error")
	}
	afterRejectedPush, err := client.Log(ctx, dir, first.ChangeID, 1)
	if err != nil || len(afterRejectedPush) != 1 {
		t.Fatalf("Log after rejected push: %v (len=%d)", err, len(afterRejectedPush))
	}
	for _, name := range afterRejectedPush[0].Bookmarks {
		if strings.HasPrefix(name, "push-") {
			t.Fatalf("rejected push created generated bookmark %q", name)
		}
	}
	if _, err := client.SetBookmark(ctx, dir, "main", first.ChangeID, false); err != nil {
		t.Fatalf("SetBookmark(main): %v", err)
	}

	pushOut, err := client.GitPush(ctx, dir, "main", "", "origin", true)
	if err != nil {
		t.Fatalf("GitPush(main): %v", err)
	}
	if !strings.Contains(pushOut, "main") {
		t.Errorf("GitPush output = %q, want it to mention main", pushOut)
	}
	remoteRef := runGit(t, "", "--git-dir", bare, "rev-parse", "refs/heads/main")
	if remoteRef == "" {
		t.Fatal("remote main ref is empty after push")
	}
	pushedCommit, err := client.Log(ctx, dir, first.ChangeID, 1)
	if err != nil || len(pushedCommit) != 1 {
		t.Fatalf("Log(first after push): %v (len=%d)", err, len(pushedCommit))
	}
	if !hasString(pushedCommit[0].Bookmarks, "main") {
		t.Errorf("local bookmarks after push = %v, want main", pushedCommit[0].Bookmarks)
	}
	if !hasString(pushedCommit[0].RemoteBookmarks, "main@origin") {
		t.Errorf("remote bookmarks after push = %v, want main@origin", pushedCommit[0].RemoteBookmarks)
	}
	if hasString(pushedCommit[0].RemoteBookmarks, "main@git") {
		t.Errorf("remote bookmarks after push = %v, must not include the internal @git remote", pushedCommit[0].RemoteBookmarks)
	}

	// A remote bookmark must not leak into the local bookmarks list when the
	// local bookmark points elsewhere.
	if _, err := client.SetBookmark(ctx, dir, "main", "root()", true); err != nil {
		t.Fatalf("SetBookmark(main, root()): %v", err)
	}
	movedCommit, err := client.Log(ctx, dir, first.ChangeID, 1)
	if err != nil || len(movedCommit) != 1 {
		t.Fatalf("Log(first after moving main away): %v (len=%d)", err, len(movedCommit))
	}
	if hasString(movedCommit[0].Bookmarks, "main") {
		t.Errorf("local bookmarks after moving main away = %v, must not contain main", movedCommit[0].Bookmarks)
	}
	if !hasString(movedCommit[0].RemoteBookmarks, "main@origin") {
		t.Errorf("remote bookmarks after moving main away = %v, want main@origin", movedCommit[0].RemoteBookmarks)
	}
	if _, err := client.SetBookmark(ctx, dir, "main", first.ChangeID, false); err != nil {
		t.Fatalf("SetBookmark(main, first): %v", err)
	}

	// Add a new commit to the bare remote through a regular git clone.
	gitWork := filepath.Join(t.TempDir(), "work")
	runGit(t, "", "clone", "-q", bare, gitWork)
	runGit(t, gitWork, "config", "user.name", "Remote User")
	runGit(t, gitWork, "config", "user.email", "remote@example.com")
	writeTestFile(t, gitWork, "remote.txt", "from remote\n")
	runGit(t, gitWork, "add", "remote.txt")
	runGit(t, gitWork, "commit", "-q", "-m", "remote change")
	runGit(t, gitWork, "push", "-q", "origin", "HEAD:main")

	fetchOut, err := client.GitFetch(ctx, dir, "origin")
	if err != nil {
		t.Fatalf("GitFetch(origin): %v", err)
	}
	if strings.TrimSpace(fetchOut) == "" {
		t.Error("GitFetch returned empty output, want status message")
	}
	all, err := client.Log(ctx, dir, "all()", 20)
	if err != nil {
		t.Fatalf("Log(all()) after fetch: %v", err)
	}
	if !containsDescription(all, "remote change") {
		t.Fatalf("fetched commit not found in log: %+v", all)
	}

	pullOut, err := client.GitPull(ctx, dir, "origin")
	if err != nil {
		t.Fatalf("GitPull(origin): %v", err)
	}
	if strings.TrimSpace(pullOut) == "" {
		t.Error("GitPull returned empty output, want combined fetch/rebase status")
	}
	parentCommits, err := client.Log(ctx, dir, "@-", 1)
	if err != nil || len(parentCommits) != 1 {
		t.Fatalf("Log(@-) after pull: %v (len=%d)", err, len(parentCommits))
	}
	if !strings.Contains(parentCommits[0].Description, "remote change") {
		t.Errorf("working copy parent after pull = %q, want remote change", parentCommits[0].Description)
	}
}

func containsDescription(commits []Commit, needle string) bool {
	for _, commit := range commits {
		if strings.Contains(commit.Description, needle) {
			return true
		}
	}
	return false
}

func TestClientIntegration(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)

	dir := t.TempDir()
	runJJ(t, bin, "", "git", "init", dir)
	runJJ(t, bin, dir, "config", "set", "--repo", "user.name", "Redpen Test")
	runJJ(t, bin, dir, "config", "set", "--repo", "user.email", "redpen@example.com")

	root, err := client.ValidateRepo(ctx, dir)
	if err != nil {
		t.Fatalf("ValidateRepo(%q): %v", dir, err)
	}
	wantRoot := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		wantRoot = resolved
	}
	if root != wantRoot {
		t.Fatalf("ValidateRepo root = %q, want %q", root, wantRoot)
	}

	if _, err := client.ValidateRepo(ctx, t.TempDir()); err == nil {
		t.Fatal("ValidateRepo accepted a directory without .jj")
	}

	logOne := func(revset string) Commit {
		t.Helper()
		commits, err := client.Log(ctx, root, revset, 1)
		if err != nil {
			t.Fatalf("Log(%q): %v", revset, err)
		}
		if len(commits) != 1 {
			t.Fatalf("Log(%q) returned %d commits, want 1", revset, len(commits))
		}
		return commits[0]
	}

	// Commit 1: initial files.
	writeTestFile(t, dir, "a.txt", "one\ntwo\n")
	writeTestFile(t, dir, "b.txt", "keep\n")
	runJJ(t, bin, dir, "describe", "-m", "initial commit")
	initial := logOne("@")

	// Commit 2: modify a.txt, add new.txt, delete b.txt.
	runJJ(t, bin, dir, "new", "-m", "modify and add")
	writeTestFile(t, dir, "a.txt", "one\nTWO\nthree\n")
	writeTestFile(t, dir, "new.txt", "brand new\n")
	if err := os.Remove(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatalf("remove b.txt: %v", err)
	}
	runJJ(t, bin, dir, "describe", "-m", "modify and add")
	modified := logOne("@")

	// Commit 3: rename new.txt -> renamed.txt.
	runJJ(t, bin, dir, "new", "-m", "rename file")
	if err := os.Rename(filepath.Join(dir, "new.txt"), filepath.Join(dir, "renamed.txt")); err != nil {
		t.Fatalf("rename new.txt: %v", err)
	}
	runJJ(t, bin, dir, "describe", "-m", "rename file")
	renamed := logOne("@")

	// Commit 4: empty working-copy commit.
	runJJ(t, bin, dir, "new", "-m", "empty commit")
	empty := logOne("@")

	// --- Log ---
	commits, err := client.Log(ctx, root, "all()", 10)
	if err != nil {
		t.Fatalf("Log(all()): %v", err)
	}
	if len(commits) != 5 { // four commits plus the root commit
		t.Fatalf("Log(all()) returned %d commits, want 5", len(commits))
	}
	if commits[0].ChangeID != empty.ChangeID || commits[1].ChangeID != renamed.ChangeID ||
		commits[2].ChangeID != modified.ChangeID || commits[3].ChangeID != initial.ChangeID {
		t.Fatalf("unexpected commit order: %+v", commits)
	}

	if len(empty.ChangeID) != 32 || len(empty.CommitID) != 40 {
		t.Errorf("unexpected id lengths: change=%q commit=%q", empty.ChangeID, empty.CommitID)
	}
	if empty.ChangeIDShort != empty.ChangeID[:8] || empty.CommitIDShort != empty.CommitID[:8] {
		t.Errorf("short ids = %q/%q, want prefixes of %q/%q",
			empty.ChangeIDShort, empty.CommitIDShort, empty.ChangeID, empty.CommitID)
	}
	if !empty.Empty || !empty.CurrentWorkingCopy {
		t.Errorf("empty commit flags = empty:%v cwc:%v, want true/true", empty.Empty, empty.CurrentWorkingCopy)
	}
	if modified.Empty {
		t.Errorf("modified commit should not be empty")
	}
	modifiedAfterNew := logOne(modified.ChangeID)
	if modifiedAfterNew.CurrentWorkingCopy {
		t.Errorf("modified commit is still marked as working copy after jj new")
	}
	if logOne(initial.ChangeID).CurrentWorkingCopy {
		t.Errorf("initial commit is still marked as working copy")
	}
	if modified.AuthorName != "Redpen Test" || modified.AuthorEmail != "redpen@example.com" {
		t.Errorf("author = %q <%q>, want Redpen Test <redpen@example.com>", modified.AuthorName, modified.AuthorEmail)
	}
	if len(modified.Parents) != 1 || modified.Parents[0] != initial.CommitID {
		t.Errorf("modified parents = %v, want [%s]", modified.Parents, initial.CommitID)
	}
	if !strings.Contains(modified.Description, "modify and add") {
		t.Errorf("description = %q, want it to contain %q", modified.Description, "modify and add")
	}

	defaultCommits, err := client.Log(ctx, root, "", 2)
	if err != nil {
		t.Fatalf("Log(default): %v", err)
	}
	if len(defaultCommits) != 2 {
		t.Fatalf("Log(default) returned %d commits, want 2", len(defaultCommits))
	}
	if defaultCommits[0].ChangeID != empty.ChangeID {
		t.Errorf("default log first commit = %s, want working copy %s", defaultCommits[0].ChangeID, empty.ChangeID)
	}

	limited, err := client.Log(ctx, root, "all()", 1)
	if err != nil {
		t.Fatalf("Log(limit 1): %v", err)
	}
	if len(limited) != 1 {
		t.Fatalf("Log(limit 1) returned %d commits, want 1", len(limited))
	}

	// --- CommitInfo ---
	info, files, err := client.CommitInfo(ctx, root, initial.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(initial): %v", err)
	}
	if info.ChangeID != initial.ChangeID {
		t.Errorf("initial info change id = %s, want %s", info.ChangeID, initial.ChangeID)
	}
	initialSummary := summaryByPath(files)
	if len(files) != 2 {
		t.Fatalf("initial summary has %d files, want 2: %+v", len(files), files)
	}
	if f := initialSummary["a.txt"]; f.Status != "added" {
		t.Errorf("initial a.txt summary = %+v, want added", f)
	}
	if f := initialSummary["b.txt"]; f.Status != "added" {
		t.Errorf("initial b.txt summary = %+v, want added", f)
	}

	_, files, err = client.CommitInfo(ctx, root, modified.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(modified): %v", err)
	}
	modifiedSummary := summaryByPath(files)
	if len(files) != 3 {
		t.Fatalf("modified summary has %d files, want 3: %+v", len(files), files)
	}
	if f := modifiedSummary["a.txt"]; f.Status != "modified" {
		t.Errorf("modified a.txt summary = %+v, want modified", f)
	}
	if f := modifiedSummary["new.txt"]; f.Status != "added" {
		t.Errorf("modified new.txt summary = %+v, want added", f)
	}
	if f := modifiedSummary["b.txt"]; f.Status != "deleted" {
		t.Errorf("modified b.txt summary = %+v, want deleted", f)
	}

	_, files, err = client.CommitInfo(ctx, root, renamed.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(renamed): %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("renamed summary has %d files, want 1: %+v", len(files), files)
	}
	if f := files[0]; f.Status != "renamed" || f.Path != "renamed.txt" || f.OldPath != "new.txt" {
		t.Errorf("renamed summary = %+v, want renamed new.txt -> renamed.txt", f)
	}

	info, files, err = client.CommitInfo(ctx, root, empty.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(empty): %v", err)
	}
	if !info.Empty {
		t.Errorf("empty commit info Empty = false")
	}
	if files == nil || len(files) != 0 {
		t.Errorf("empty commit summary = %#v, want empty non-nil slice", files)
	}

	// --- Diff ---
	initialDiff, err := client.Diff(ctx, root, initial.CommitID, "", 3)
	if err != nil {
		t.Fatalf("Diff(initial): %v", err)
	}
	if len(initialDiff) != 2 {
		t.Fatalf("initial diff has %d files, want 2", len(initialDiff))
	}
	initialFiles := diffFilesByPath(initialDiff)
	if f := initialFiles["a.txt"]; f.Status != "added" || f.Additions != 2 || f.Deletions != 0 {
		t.Errorf("initial a.txt diff = %+v, want added +2/-0", f)
	}
	if f := initialFiles["b.txt"]; f.Status != "added" || f.Additions != 1 {
		t.Errorf("initial b.txt diff = %+v, want added +1", f)
	}

	modifiedDiff, err := client.Diff(ctx, root, modified.CommitID, "", 3)
	if err != nil {
		t.Fatalf("Diff(modified): %v", err)
	}
	if len(modifiedDiff) != 3 {
		t.Fatalf("modified diff has %d files, want 3", len(modifiedDiff))
	}
	modifiedFiles := diffFilesByPath(modifiedDiff)
	if f := modifiedFiles["a.txt"]; f.Status != "modified" || f.Additions != 2 || f.Deletions != 1 {
		t.Errorf("modified a.txt diff = %+v, want modified +2/-1", f)
	}
	if f := modifiedFiles["new.txt"]; f.Status != "added" || f.Additions != 1 {
		t.Errorf("modified new.txt diff = %+v, want added +1", f)
	}
	if f := modifiedFiles["b.txt"]; f.Status != "deleted" || f.Deletions != 1 {
		t.Errorf("modified b.txt diff = %+v, want deleted -1", f)
	}
	if len(modifiedFiles["a.txt"].Hunks) == 0 {
		t.Error("modified a.txt diff has no hunks")
	}

	fileDiff, err := client.Diff(ctx, root, modified.CommitID, "a.txt", 1)
	if err != nil {
		t.Fatalf("Diff(modified, a.txt): %v", err)
	}
	if len(fileDiff) != 1 || fileDiff[0].NewPath != "a.txt" {
		t.Errorf("filtered diff = %+v, want only a.txt", fileDiff)
	}

	renamedDiff, err := client.Diff(ctx, root, renamed.CommitID, "", 3)
	if err != nil {
		t.Fatalf("Diff(renamed): %v", err)
	}
	if len(renamedDiff) != 1 {
		t.Fatalf("renamed diff has %d files, want 1", len(renamedDiff))
	}
	if f := renamedDiff[0]; f.Status != "renamed" || f.OldPath != "new.txt" || f.NewPath != "renamed.txt" {
		t.Errorf("renamed diff = %+v, want new.txt -> renamed.txt", f)
	}

	emptyDiff, err := client.Diff(ctx, root, empty.CommitID, "", 3)
	if err != nil {
		t.Fatalf("Diff(empty): %v", err)
	}
	if emptyDiff == nil || len(emptyDiff) != 0 {
		t.Errorf("empty diff = %#v, want empty non-nil slice", emptyDiff)
	}

	// --- Amend: change_id stays stable, commit_id changes ---
	oldChangeID := modified.ChangeID
	oldCommitID := modified.CommitID
	runJJ(t, bin, dir, "describe", "-r", oldChangeID, "-m", "modify and add (amended)")

	amended, err := client.Log(ctx, root, oldChangeID, 1)
	if err != nil {
		t.Fatalf("Log(amended): %v", err)
	}
	if len(amended) != 1 {
		t.Fatalf("Log(amended) returned %d commits, want 1", len(amended))
	}
	if amended[0].ChangeID != oldChangeID {
		t.Errorf("change id changed after amend: %s -> %s", oldChangeID, amended[0].ChangeID)
	}
	if amended[0].CommitID == oldCommitID {
		t.Errorf("commit id did not change after amend: %s", oldCommitID)
	}
	if !strings.Contains(amended[0].Description, "amended") {
		t.Errorf("amended description = %q, want it to contain %q", amended[0].Description, "amended")
	}

	amendedInfo, _, err := client.CommitInfo(ctx, root, oldChangeID)
	if err != nil {
		t.Fatalf("CommitInfo(amended): %v", err)
	}
	if amendedInfo.ChangeID != oldChangeID || amendedInfo.CommitID != amended[0].CommitID {
		t.Errorf("amended CommitInfo = change %s commit %s, want change %s commit %s",
			amendedInfo.ChangeID, amendedInfo.CommitID, oldChangeID, amended[0].CommitID)
	}
}

func TestWorkspaceInspectionLabelsAndWriteLock(t *testing.T) {
	ctx := testContext(t)
	bin := jjBinary(t)
	client := NewClient(bin)
	mainDir := setupWriteRepo(t, bin)

	writeTestFile(t, mainDir, "a.txt", "one\n")
	runJJ(t, bin, mainDir, "describe", "-m", "main work")

	sideDir := filepath.Join(t.TempDir(), "side")
	runJJ(t, bin, mainDir, "workspace", "add", sideDir)
	writeTestFile(t, sideDir, "side.txt", "side\n")
	runJJ(t, bin, sideDir, "describe", "-m", "side work")
	runJJ(t, bin, sideDir, "new", "-m", "")

	mainInfo, err := client.InspectWorkspace(ctx, mainDir)
	if err != nil {
		t.Fatalf("InspectWorkspace(main): %v", err)
	}
	sideInfo, err := client.InspectWorkspace(ctx, sideDir)
	if err != nil {
		t.Fatalf("InspectWorkspace(side): %v", err)
	}
	if mainInfo.WorkspaceName != "default" {
		t.Errorf("main workspace name = %q, want default", mainInfo.WorkspaceName)
	}
	if sideInfo.WorkspaceName != "side" {
		t.Errorf("side workspace name = %q, want side", sideInfo.WorkspaceName)
	}
	if mainInfo.SharedRepoPath == "" || mainInfo.SharedRepoPath != sideInfo.SharedRepoPath {
		t.Fatalf("shared repo paths = %q and %q, want equal non-empty", mainInfo.SharedRepoPath, sideInfo.SharedRepoPath)
	}
	wantSideRoot, err := filepath.EvalSymlinks(sideDir)
	if err != nil {
		wantSideRoot = sideDir
	}
	if sideInfo.WorkspaceRoot != wantSideRoot {
		t.Errorf("side workspace root = %q, want %q", sideInfo.WorkspaceRoot, wantSideRoot)
	}
	validatedRoot, err := client.ValidateRepo(ctx, sideDir)
	if err != nil {
		t.Fatalf("ValidateRepo(side): %v", err)
	}
	if validatedRoot != wantSideRoot {
		t.Errorf("ValidateRepo(side) = %q, want %q", validatedRoot, wantSideRoot)
	}

	// The default log from the main workspace includes commits on the side
	// workspace branch, even when they are not themselves heads.
	defaultCommits, err := client.Log(ctx, mainDir, "", 20)
	if err != nil {
		t.Fatalf("Log(default from main): %v", err)
	}
	if !containsDescription(defaultCommits, "side work") {
		t.Fatalf("default log from main workspace missing side branch commit: %+v", defaultCommits)
	}

	// Log output labels both workspaces' working-copy commits.
	commits, err := client.Log(ctx, sideDir, "all()", 20)
	if err != nil {
		t.Fatalf("Log(side all()): %v", err)
	}
	var sideCurrent, mainOther bool
	for _, commit := range commits {
		if commit.WorkingCopies == nil {
			t.Fatalf("commit %s has nil WorkingCopies", commit.ChangeIDShort)
		}
		if commit.CurrentWorkingCopy && hasString(commit.WorkingCopies, "side") {
			sideCurrent = true
		}
		if !commit.CurrentWorkingCopy && hasString(commit.WorkingCopies, "default") {
			mainOther = true
		}
	}
	if !sideCurrent {
		t.Errorf("side current working-copy commit not labeled with workspace side: %+v", commits)
	}
	if !mainOther {
		t.Errorf("default workspace working-copy commit not labeled as non-current from side: %+v", commits)
	}

	// Writes from both workspaces serialize on the shared repository lock.
	if client.repoLock(mainDir) != client.repoLock(sideDir) {
		t.Fatal("repoLock(main) and repoLock(side) returned different mutexes")
	}
}
