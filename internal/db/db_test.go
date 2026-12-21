package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"redpen/internal/repoinfo"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "data", "redpen.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return store
}

func mustMkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", path, err)
	}
	return path
}

func intPtr(value int) *int {
	return &value
}

func TestOpenAppliesPragmasSchemaAndCreatesDirectories(t *testing.T) {
	ctx := testContext(t)
	dbPath := filepath.Join(t.TempDir(), "deep", "dir", "redpen.db")

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database file was not created: %v", err)
	}

	var journalMode string
	if err := store.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}

	var foreignKeys int
	if err := store.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}

	var busyTimeout int
	if err := store.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("query busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}

	for _, table := range []string{"repositories", "comment_threads", "comments"} {
		var count int
		err := store.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&count)
		if err != nil {
			t.Fatalf("check table %q: %v", table, err)
		}
		if count != 1 {
			t.Errorf("table %q not found (count=%d)", table, count)
		}
	}

	if _, err := Open("   "); err == nil {
		t.Fatal("Open with blank path succeeded, want error")
	}
}

func TestRepositoryCRUDAndNormalization(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)

	root := t.TempDir()
	projectPath := mustMkdir(t, filepath.Join(root, "project"))
	betaPath := mustMkdir(t, filepath.Join(root, "beta"))

	repo, err := store.CreateRepo(ctx, "", projectPath+string(filepath.Separator), "")
	if err != nil {
		t.Fatalf("CreateRepo project: %v", err)
	}
	wantPath, err := normalizePath(projectPath)
	if err != nil {
		t.Fatalf("normalizePath: %v", err)
	}
	if repo.ID == "" {
		t.Error("repo ID is empty")
	}
	if repo.Name != "project" {
		t.Errorf("repo.Name = %q, want %q", repo.Name, "project")
	}
	if repo.Path != wantPath {
		t.Errorf("repo.Path = %q, want %q", repo.Path, wantPath)
	}
	if repo.DefaultRevset != "" {
		t.Errorf("repo.DefaultRevset = %q, want empty", repo.DefaultRevset)
	}
	if repo.UnresolvedCount != 0 {
		t.Errorf("repo.UnresolvedCount = %d, want 0", repo.UnresolvedCount)
	}
	if repo.CreatedAt == "" || repo.UpdatedAt == "" {
		t.Error("repo timestamps must be populated")
	}

	// Symlink paths normalize to the same canonical path, so registering the
	// symlink must conflict with the existing repository path.
	linkPath := filepath.Join(root, "project-link")
	if err := os.Symlink(projectPath, linkPath); err == nil {
		if _, err := store.CreateRepo(ctx, "link", linkPath, ""); err == nil {
			t.Error("CreateRepo via symlink succeeded, want unique path error")
		}
	}

	if _, err := store.CreateRepo(ctx, "project", betaPath, ""); err == nil {
		t.Error("CreateRepo with duplicate name succeeded, want error")
	}
	if _, err := store.CreateRepo(ctx, "", projectPath, ""); err == nil {
		t.Error("CreateRepo with duplicate path succeeded, want error")
	}

	beta, err := store.CreateRepo(ctx, "beta", betaPath, "heads(all())")
	if err != nil {
		t.Fatalf("CreateRepo beta: %v", err)
	}

	repos, err := store.ListRepos(ctx)
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	if len(repos) != 2 {
		t.Fatalf("ListRepos length = %d, want 2", len(repos))
	}
	if repos[0].Name != "beta" || repos[1].Name != "project" {
		t.Fatalf("ListRepos order = [%s, %s], want [beta, project]", repos[0].Name, repos[1].Name)
	}

	got, err := store.GetRepo(ctx, repo.ID)
	if err != nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if got.Path != wantPath {
		t.Errorf("GetRepo path = %q, want %q", got.Path, wantPath)
	}

	if _, err := store.GetRepo(ctx, "missing"); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("GetRepo(missing) error = %v, want ErrRepoNotFound", err)
	}

	movedPath := mustMkdir(t, filepath.Join(root, "project-moved"))
	updated, err := store.UpdateRepo(ctx, repo.ID, "alpha", movedPath, "ancestors(@, 5)")
	if err != nil {
		t.Fatalf("UpdateRepo: %v", err)
	}
	if updated.Name != "alpha" || updated.DefaultRevset != "ancestors(@, 5)" {
		t.Errorf("UpdateRepo got name=%q revset=%q", updated.Name, updated.DefaultRevset)
	}
	wantMovedPath, err := normalizePath(movedPath)
	if err != nil {
		t.Fatalf("normalizePath(moved): %v", err)
	}
	if updated.Path != wantMovedPath {
		t.Errorf("UpdateRepo path = %q, want %q", updated.Path, wantMovedPath)
	}
	if updated.UpdatedAt == "" {
		t.Error("UpdateRepo did not set updated_at")
	}
	if _, err := store.UpdateRepo(ctx, repo.ID, "", movedPath, ""); err == nil {
		t.Error("UpdateRepo with empty name succeeded, want error")
	}
	if _, err := store.UpdateRepo(ctx, repo.ID, "alpha", "", ""); err == nil {
		t.Error("UpdateRepo with empty path succeeded, want error")
	}
	if _, err := store.UpdateRepo(ctx, repo.ID, "alpha", betaPath, ""); err == nil {
		t.Error("UpdateRepo with duplicate path succeeded, want error")
	}
	if _, err := store.UpdateRepo(ctx, repo.ID, "beta", movedPath, ""); err == nil {
		t.Error("UpdateRepo with duplicate name succeeded, want error")
	}
	if _, err := store.UpdateRepo(ctx, "missing", "x", movedPath, ""); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("UpdateRepo(missing) error = %v, want ErrRepoNotFound", err)
	}

	if err := store.DeleteRepo(ctx, beta.ID); err != nil {
		t.Fatalf("DeleteRepo: %v", err)
	}
	if _, err := store.GetRepo(ctx, beta.ID); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("GetRepo after delete error = %v, want ErrRepoNotFound", err)
	}
	if err := store.DeleteRepo(ctx, beta.ID); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("second DeleteRepo error = %v, want ErrRepoNotFound", err)
	}
}

func TestFindRepoByIdentifierAndSubdirectories(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)

	root := t.TempDir()
	redPath := mustMkdir(t, filepath.Join(root, "red"))
	redSubPath := mustMkdir(t, filepath.Join(redPath, "sub"))
	redpenPath := mustMkdir(t, filepath.Join(root, "redpen"))
	redpenWebPath := mustMkdir(t, filepath.Join(redpenPath, "web"))
	nestedPath := mustMkdir(t, filepath.Join(root, "nested"))
	nestedPkgPath := mustMkdir(t, filepath.Join(nestedPath, "pkg"))
	nestedDeepPath := mustMkdir(t, filepath.Join(nestedPkgPath, "deep"))

	repoRed, err := store.CreateRepo(ctx, "red", redPath, "")
	if err != nil {
		t.Fatalf("CreateRepo red: %v", err)
	}
	repoRedpen, err := store.CreateRepo(ctx, "redpen", redpenPath, "")
	if err != nil {
		t.Fatalf("CreateRepo redpen: %v", err)
	}
	repoNested, err := store.CreateRepo(ctx, "nested", nestedPath, "")
	if err != nil {
		t.Fatalf("CreateRepo nested: %v", err)
	}
	repoNestedPkg, err := store.CreateRepo(ctx, "nested-pkg", nestedPkgPath, "")
	if err != nil {
		t.Fatalf("CreateRepo nested-pkg: %v", err)
	}

	tests := []struct {
		name       string
		identifier string
		wantID     string
	}{
		{name: "exact id", identifier: repoRedpen.ID, wantID: repoRedpen.ID},
		{name: "exact name", identifier: "red", wantID: repoRed.ID},
		{name: "exact path red", identifier: redPath, wantID: repoRed.ID},
		{name: "exact path redpen", identifier: redpenPath, wantID: repoRedpen.ID},
		{name: "subdirectory red", identifier: redSubPath, wantID: repoRed.ID},
		{name: "subdirectory redpen", identifier: redpenWebPath, wantID: repoRedpen.ID},
		{name: "nonexistent child under red", identifier: filepath.Join(redPath, "ghost", "file.go"), wantID: repoRed.ID},
		{name: "nearest registered parent", identifier: nestedDeepPath, wantID: repoNestedPkg.ID},
		{name: "parent registered repo", identifier: filepath.Join(nestedPath, "other"), wantID: repoNested.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.FindRepoByIdentifier(ctx, tt.identifier)
			if err != nil {
				t.Fatalf("FindRepoByIdentifier(%q): %v", tt.identifier, err)
			}
			if got.ID != tt.wantID {
				t.Fatalf("FindRepoByIdentifier(%q) = %s (%s), want %s", tt.identifier, got.ID, got.Name, tt.wantID)
			}
		})
	}

	// A sibling directory whose name merely starts with an existing repo's
	// name must not match (e.g. /tmp/red vs /tmp/redpen).
	if got, err := store.FindRepoByIdentifier(ctx, redPath); err != nil || got.ID != repoRed.ID {
		t.Fatalf("red path matched %+v, %v; want red repo", got, err)
	}
	if got, err := store.FindRepoByIdentifier(ctx, redpenPath); err != nil || got.ID != repoRedpen.ID {
		t.Fatalf("redpen path matched %+v, %v; want redpen repo", got, err)
	}
	noMatchPath := filepath.Join(root, "redpen-other")
	if _, err := store.FindRepoByIdentifier(ctx, noMatchPath); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("FindRepoByIdentifier(%q) error = %v, want ErrRepoNotFound", noMatchPath, err)
	}
	if _, err := store.FindRepoByIdentifier(ctx, ""); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("FindRepoByIdentifier(empty) error = %v, want ErrRepoNotFound", err)
	}
	if _, err := store.FindRepoByIdentifier(ctx, "does-not-exist"); !errors.Is(err, ErrRepoNotFound) {
		t.Fatalf("FindRepoByIdentifier(unknown) error = %v, want ErrRepoNotFound", err)
	}
}

func TestCreateAndGetThread(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	repo := mustCreateRepo(t, store, "repo")

	thread, err := store.CreateThread(ctx, CreateThreadInput{
		RepoID:      repo.ID,
		ChangeID:    "change1234567890",
		CommitID:    "commit1234567890",
		FilePath:    "internal/db/db.go",
		Side:        "new",
		StartLine:   intPtr(10),
		EndLine:     intPtr(12),
		LineSnippet: "db, err := Open(path)",
		Body:        "Please handle errors here.",
	})
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}

	if thread.ID == "" {
		t.Error("thread ID is empty")
	}
	if thread.RepoID != repo.ID || thread.RepoName != repo.Name || thread.RepoPath != repo.Path {
		t.Errorf("thread repo fields = (%q, %q, %q), want (%q, %q, %q)",
			thread.RepoID, thread.RepoName, thread.RepoPath, repo.ID, repo.Name, repo.Path)
	}
	if thread.ChangeID != "change1234567890" || thread.CommitID != "commit1234567890" {
		t.Errorf("thread change/commit = %q/%q", thread.ChangeID, thread.CommitID)
	}
	if thread.FilePath != "internal/db/db.go" || thread.Side != "new" {
		t.Errorf("thread file/side = %q/%q", thread.FilePath, thread.Side)
	}
	if thread.StartLine == nil || *thread.StartLine != 10 || thread.EndLine == nil || *thread.EndLine != 12 {
		t.Errorf("thread lines = %v..%v, want 10..12", thread.StartLine, thread.EndLine)
	}
	if thread.LineSnippet != "db, err := Open(path)" {
		t.Errorf("thread snippet = %q", thread.LineSnippet)
	}
	if thread.Status != "unresolved" || thread.ResolvedBy != "" || thread.ResolvedAt != nil {
		t.Errorf("thread status/resolution = %q/%q/%v", thread.Status, thread.ResolvedBy, thread.ResolvedAt)
	}
	if len(thread.Comments) != 1 {
		t.Fatalf("thread comments = %d, want 1", len(thread.Comments))
	}
	initial := thread.Comments[0]
	if initial.Body != "Please handle errors here." {
		t.Errorf("initial body = %q", initial.Body)
	}
	if initial.AuthorType != "user" || initial.AuthorName != "user" {
		t.Errorf("initial author = %q/%q, want user/user", initial.AuthorType, initial.AuthorName)
	}
	if initial.ThreadID != thread.ID {
		t.Errorf("initial comment thread ID = %q, want %q", initial.ThreadID, thread.ID)
	}
	if initial.CreatedAt == "" || initial.UpdatedAt == "" {
		t.Error("initial comment timestamps must be populated")
	}

	got, err := store.GetThread(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetThread: %v", err)
	}
	if got.ID != thread.ID || len(got.Comments) != 1 || got.Comments[0].ID != initial.ID {
		t.Fatalf("GetThread returned %+v", got)
	}

	commitThread, err := store.CreateThread(ctx, CreateThreadInput{
		RepoID:     repo.ID,
		ChangeID:   "change000",
		CommitID:   "commit000",
		Body:       "Whole commit comment",
		AuthorType: "agent",
		AuthorName: "opencode",
	})
	if err != nil {
		t.Fatalf("CreateThread with defaults: %v", err)
	}
	if commitThread.Side != "commit" {
		t.Errorf("default side = %q, want commit", commitThread.Side)
	}
	if commitThread.Comments[0].AuthorType != "agent" || commitThread.Comments[0].AuthorName != "opencode" {
		t.Errorf("explicit author = %q/%q, want agent/opencode",
			commitThread.Comments[0].AuthorType, commitThread.Comments[0].AuthorName)
	}

	if _, err := store.GetThread(ctx, "missing"); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("GetThread(missing) error = %v, want ErrThreadNotFound", err)
	}
	if _, err := store.CreateThread(ctx, CreateThreadInput{
		RepoID: "missing", ChangeID: "c", CommitID: "d", Body: "x",
	}); err == nil {
		t.Fatal("CreateThread with missing repo succeeded, want foreign key error")
	}
}

func TestListThreadsFilteringAndComments(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	repoA := mustCreateRepo(t, store, "repo-a")
	repoB := mustCreateRepo(t, store, "repo-b")

	t1 := mustCreateThread(t, store, repoA.ID, "abcdef123456", "1111aaaa", "file1.go", "first")
	mustAddReply(t, store, t1.ID, "user", "user", "first reply")
	t2 := mustCreateThread(t, store, repoA.ID, "abcdef999999", "2222bbbb", "file2.go", "second")
	t3 := mustCreateThread(t, store, repoA.ID, "ffff0000", "3333cccc", "file3.go", "third")
	t4 := mustCreateThread(t, store, repoB.ID, "abcdef123456", "4444dddd", "file4.go", "fourth")

	if _, err := store.SetThreadStatus(ctx, t2.ID, "resolved", "agent"); err != nil {
		t.Fatalf("resolve t2: %v", err)
	}

	tests := []struct {
		name   string
		filter ListThreadsFilter
		want   []string
	}{
		{
			name:   "by repo",
			filter: ListThreadsFilter{RepoID: repoA.ID},
			want:   []string{t1.ID, t2.ID, t3.ID},
		},
		{
			name:   "change prefix across repos",
			filter: ListThreadsFilter{ChangeID: "abcdef"},
			want:   []string{t1.ID, t2.ID, t4.ID},
		},
		{
			name:   "change prefix with repo",
			filter: ListThreadsFilter{RepoID: repoA.ID, ChangeID: "abcdef1"},
			want:   []string{t1.ID},
		},
		{
			name:   "full change id",
			filter: ListThreadsFilter{ChangeID: "ffff0000"},
			want:   []string{t3.ID},
		},
		{
			name:   "commit prefix",
			filter: ListThreadsFilter{CommitID: "2222"},
			want:   []string{t2.ID},
		},
		{
			name:   "unresolved",
			filter: ListThreadsFilter{Status: "unresolved"},
			want:   []string{t1.ID, t3.ID, t4.ID},
		},
		{
			name:   "resolved",
			filter: ListThreadsFilter{Status: "resolved"},
			want:   []string{t2.ID},
		},
		{
			name:   "all empty",
			filter: ListThreadsFilter{Status: ""},
			want:   []string{t1.ID, t2.ID, t3.ID, t4.ID},
		},
		{
			name:   "all explicit",
			filter: ListThreadsFilter{Status: "all"},
			want:   []string{t1.ID, t2.ID, t3.ID, t4.ID},
		},
		{
			name:   "combined",
			filter: ListThreadsFilter{RepoID: repoA.ID, ChangeID: "abcdef", Status: "unresolved"},
			want:   []string{t1.ID},
		},
		{
			name:   "no match",
			filter: ListThreadsFilter{ChangeID: "zzz"},
			want:   []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			threads, err := store.ListThreads(ctx, tt.filter)
			if err != nil {
				t.Fatalf("ListThreads: %v", err)
			}
			if len(threads) != len(tt.want) {
				t.Fatalf("got %d threads, want %d", len(threads), len(tt.want))
			}
			wantSet := make(map[string]bool, len(tt.want))
			for _, id := range tt.want {
				wantSet[id] = true
			}
			for _, thread := range threads {
				if !wantSet[thread.ID] {
					t.Errorf("unexpected thread %s", thread.ID)
				}
				if thread.RepoName == "" || thread.RepoPath == "" {
					t.Errorf("thread %s missing repo name/path", thread.ID)
				}
				if len(thread.Comments) == 0 {
					t.Errorf("thread %s has no comments", thread.ID)
				}
			}
		})
	}

	threads, err := store.ListThreads(ctx, ListThreadsFilter{RepoID: repoA.ID, ChangeID: "abcdef123456"})
	if err != nil {
		t.Fatalf("ListThreads t1: %v", err)
	}
	if len(threads) != 1 {
		t.Fatalf("got %d threads, want 1", len(threads))
	}
	if len(threads[0].Comments) != 2 {
		t.Fatalf("t1 comments = %d, want 2", len(threads[0].Comments))
	}
	if threads[0].Comments[0].Body != "first" || threads[0].Comments[1].Body != "first reply" {
		t.Errorf("comments out of order: %+v", threads[0].Comments)
	}

	if _, err := store.ListThreads(ctx, ListThreadsFilter{Status: "bogus"}); err == nil {
		t.Fatal("ListThreads with invalid status succeeded, want error")
	}
}

func TestAddReplyResolveAndReopen(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	repo := mustCreateRepo(t, store, "repo")
	thread := mustCreateThread(t, store, repo.ID, "changeA", "commitA", "file.go", "original comment")

	replied, err := store.AddReply(ctx, thread.ID, "agent", "opencode", "fixed in next amend")
	if err != nil {
		t.Fatalf("AddReply: %v", err)
	}
	if len(replied.Comments) != 2 {
		t.Fatalf("comments = %d, want 2", len(replied.Comments))
	}
	if replied.Comments[0].Body != "original comment" || replied.Comments[1].Body != "fixed in next amend" {
		t.Errorf("unexpected comment order/bodies: %+v", replied.Comments)
	}
	reply := replied.Comments[1]
	if reply.AuthorType != "agent" || reply.AuthorName != "opencode" {
		t.Errorf("reply author = %q/%q, want agent/opencode", reply.AuthorType, reply.AuthorName)
	}

	defaultReply, err := store.AddReply(ctx, thread.ID, "", "", "anonymous")
	if err != nil {
		t.Fatalf("AddReply defaults: %v", err)
	}
	if defaultReply.Comments[2].AuthorType != "user" || defaultReply.Comments[2].AuthorName != "user" {
		t.Errorf("default reply author = %q/%q, want user/user",
			defaultReply.Comments[2].AuthorType, defaultReply.Comments[2].AuthorName)
	}

	if _, err := store.AddReply(ctx, "missing", "user", "user", "hello"); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("AddReply(missing) error = %v, want ErrThreadNotFound", err)
	}

	resolved, err := store.SetThreadStatus(ctx, thread.ID, "resolved", "agent")
	if err != nil {
		t.Fatalf("SetThreadStatus resolved: %v", err)
	}
	if resolved.Status != "resolved" || resolved.ResolvedBy != "agent" {
		t.Errorf("resolved status/by = %q/%q", resolved.Status, resolved.ResolvedBy)
	}
	if resolved.ResolvedAt == nil || *resolved.ResolvedAt == "" {
		t.Error("ResolvedAt not set when resolving")
	}
	if len(resolved.Comments) != 3 {
		t.Errorf("resolved thread comments = %d, want 3", len(resolved.Comments))
	}

	reopened, err := store.SetThreadStatus(ctx, thread.ID, "unresolved", "ignored")
	if err != nil {
		t.Fatalf("SetThreadStatus reopen: %v", err)
	}
	if reopened.Status != "unresolved" || reopened.ResolvedBy != "" || reopened.ResolvedAt != nil {
		t.Errorf("reopened status/by/at = %q/%q/%v", reopened.Status, reopened.ResolvedBy, reopened.ResolvedAt)
	}

	// Default resolver name when resolving without one.
	resolvedDefault, err := store.SetThreadStatus(ctx, thread.ID, "resolved", "")
	if err != nil {
		t.Fatalf("SetThreadStatus resolved default: %v", err)
	}
	if resolvedDefault.ResolvedBy != "user" {
		t.Errorf("default resolved_by = %q, want user", resolvedDefault.ResolvedBy)
	}

	if _, err := store.SetThreadStatus(ctx, thread.ID, "bogus", "user"); err == nil {
		t.Error("SetThreadStatus invalid status succeeded, want error")
	}
	if _, err := store.SetThreadStatus(ctx, "missing", "resolved", "user"); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("SetThreadStatus(missing) error = %v, want ErrThreadNotFound", err)
	}
}

func TestUpdateAndDeleteCommentsAndThreads(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	repo := mustCreateRepo(t, store, "repo")
	thread := mustCreateThread(t, store, repo.ID, "changeB", "commitB", "file.go", "initial")
	second := mustAddReply(t, store, thread.ID, "user", "user", "second")

	edited, err := store.UpdateComment(ctx, second.ID, "edited body")
	if err != nil {
		t.Fatalf("UpdateComment: %v", err)
	}
	if edited.Body != "edited body" {
		t.Errorf("edited body = %q", edited.Body)
	}
	if _, err := store.UpdateComment(ctx, "missing", "x"); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("UpdateComment(missing) error = %v, want ErrCommentNotFound", err)
	}

	if err := store.DeleteComment(ctx, thread.Comments[0].ID); err != nil {
		t.Fatalf("DeleteComment first: %v", err)
	}
	got, err := store.GetThread(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetThread after deleting first comment: %v", err)
	}
	if len(got.Comments) != 1 || got.Comments[0].ID != second.ID || got.Comments[0].Body != "edited body" {
		t.Fatalf("thread after deleting first comment = %+v", got.Comments)
	}

	if err := store.DeleteComment(ctx, second.ID); !errors.Is(err, ErrLastCommentInThread) {
		t.Fatalf("DeleteComment(last) error = %v, want ErrLastCommentInThread", err)
	}
	if err := store.DeleteComment(ctx, "missing"); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("DeleteComment(missing) error = %v, want ErrCommentNotFound", err)
	}

	// Create a thread with a reply and ensure DeleteThread cascades comments.
	cascadeThread := mustCreateThread(t, store, repo.ID, "changeC", "commitC", "other.go", "root")
	mustAddReply(t, store, cascadeThread.ID, "agent", "agent", "reply")

	if err := store.DeleteThread(ctx, cascadeThread.ID); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	if _, err := store.GetThread(ctx, cascadeThread.ID); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("GetThread after delete error = %v, want ErrThreadNotFound", err)
	}
	if err := store.DeleteThread(ctx, cascadeThread.ID); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("second DeleteThread error = %v, want ErrThreadNotFound", err)
	}
	var leftover int
	if err := store.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE thread_id = ?`, cascadeThread.ID).Scan(&leftover); err != nil {
		t.Fatalf("count leftover comments: %v", err)
	}
	if leftover != 0 {
		t.Errorf("leftover comments after thread delete = %d, want 0", leftover)
	}
}

func TestUnresolvedCountsAndRepositoryCascade(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	repoA := mustCreateRepo(t, store, "repo-a")
	repoB := mustCreateRepo(t, store, "repo-b")
	emptyRepo := mustCreateRepo(t, store, "empty")

	a1 := mustCreateThread(t, store, repoA.ID, "changeA123", "commit1", "file.go", "a1")
	mustCreateThread(t, store, repoA.ID, "changeA123", "commit2", "file.go", "a2")
	b1 := mustCreateThread(t, store, repoA.ID, "changeB456", "commit3", "file.go", "b1")
	mustCreateThread(t, store, repoA.ID, "changeC789", "commit4", "file.go", "c1")
	mustCreateThread(t, store, repoB.ID, "changeA123", "commit5", "file.go", "other repo")

	// A reply should not change unresolved counts.
	mustAddReply(t, store, a1.ID, "agent", "agent", "reply")

	counts, err := store.UnresolvedCountsByChange(ctx, repoA.ID)
	if err != nil {
		t.Fatalf("UnresolvedCountsByChange: %v", err)
	}
	if len(counts) != 3 || counts["changeA123"] != 2 || counts["changeB456"] != 1 || counts["changeC789"] != 1 {
		t.Fatalf("counts = %#v, want changeA123:2 changeB456:1 changeC789:1", counts)
	}

	if _, err := store.SetThreadStatus(ctx, b1.ID, "resolved", "agent"); err != nil {
		t.Fatalf("resolve b1: %v", err)
	}
	counts, err = store.UnresolvedCountsByChange(ctx, repoA.ID)
	if err != nil {
		t.Fatalf("UnresolvedCountsByChange after resolve: %v", err)
	}
	if _, ok := counts["changeB456"]; ok {
		t.Errorf("resolved change still present in counts: %#v", counts)
	}
	if counts["changeA123"] != 2 || counts["changeC789"] != 1 {
		t.Errorf("counts after resolve = %#v", counts)
	}

	repos, err := store.ListRepos(ctx)
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	unresolvedByRepo := map[string]int{}
	for _, repo := range repos {
		unresolvedByRepo[repo.ID] = repo.UnresolvedCount
	}
	if unresolvedByRepo[repoA.ID] != 3 {
		t.Errorf("repoA unresolved count = %d, want 3", unresolvedByRepo[repoA.ID])
	}
	if unresolvedByRepo[repoB.ID] != 1 {
		t.Errorf("repoB unresolved count = %d, want 1", unresolvedByRepo[repoB.ID])
	}
	if unresolvedByRepo[emptyRepo.ID] != 0 {
		t.Errorf("emptyRepo unresolved count = %d, want 0", unresolvedByRepo[emptyRepo.ID])
	}

	emptyCounts, err := store.UnresolvedCountsByChange(ctx, emptyRepo.ID)
	if err != nil {
		t.Fatalf("UnresolvedCountsByChange(empty): %v", err)
	}
	if emptyCounts == nil || len(emptyCounts) != 0 {
		t.Errorf("empty repo counts = %#v, want empty non-nil map", emptyCounts)
	}

	// Deleting a repo must cascade to threads and comments.
	if err := store.DeleteRepo(ctx, repoA.ID); err != nil {
		t.Fatalf("DeleteRepo repoA: %v", err)
	}
	remaining, err := store.ListThreads(ctx, ListThreadsFilter{RepoID: repoA.ID})
	if err != nil {
		t.Fatalf("ListThreads after repo delete: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("remaining threads for deleted repo = %d, want 0", len(remaining))
	}
	var commentCount int
	if err := store.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM comments c
		LEFT JOIN comment_threads t ON t.id = c.thread_id
		WHERE t.id IS NULL`).Scan(&commentCount); err != nil {
		t.Fatalf("count orphan comments: %v", err)
	}
	if commentCount != 0 {
		t.Errorf("orphan comments = %d, want 0", commentCount)
	}
}

func mustCreateRepo(t *testing.T, store *Store, name string) *Repository {
	t.Helper()
	path := mustMkdir(t, filepath.Join(t.TempDir(), name))
	repo, err := store.CreateRepo(testContext(t), name, path, "")
	if err != nil {
		t.Fatalf("CreateRepo(%q): %v", name, err)
	}
	return repo
}

func mustCreateThread(t *testing.T, store *Store, repoID, changeID, commitID, filePath, body string) *ThreadWithComments {
	t.Helper()
	thread, err := store.CreateThread(testContext(t), CreateThreadInput{
		RepoID:   repoID,
		ChangeID: changeID,
		CommitID: commitID,
		FilePath: filePath,
		Side:     "new",
		Body:     body,
	})
	if err != nil {
		t.Fatalf("CreateThread(%s, %s): %v", changeID, commitID, err)
	}
	return thread
}

func mustAddReply(t *testing.T, store *Store, threadID, authorType, authorName, body string) *Comment {
	t.Helper()
	thread, err := store.AddReply(testContext(t), threadID, authorType, authorName, body)
	if err != nil {
		t.Fatalf("AddReply(%s): %v", threadID, err)
	}
	return &thread.Comments[len(thread.Comments)-1]
}

func TestMigrationBackfillsSharedRepoPath(t *testing.T) {
	ctx := testContext(t)
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	legacyDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(legacyDir, ".jj", "repo"), 0o755); err != nil {
		t.Fatalf("mkdir legacy jj repo: %v", err)
	}

	legacy, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	if _, err := legacy.Exec(`
		CREATE TABLE repositories (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			path TEXT NOT NULL UNIQUE,
			default_revset TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
	`); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := legacy.Exec(`
		INSERT INTO repositories (id, name, path, default_revset, created_at, updated_at)
		VALUES ('legacy-id', 'legacy', ?, '', 'now', 'now');
	`, legacyDir); err != nil {
		t.Fatalf("insert legacy repo: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy db: %v", err)
	}
	defer store.Close()

	repo, err := store.GetRepo(ctx, "legacy-id")
	if err != nil {
		t.Fatalf("GetRepo legacy: %v", err)
	}
	wantShared, err := repoinfo.SharedRepoPath(legacyDir)
	if err != nil {
		t.Fatalf("SharedRepoPath(legacy): %v", err)
	}
	if repo.SharedRepoPath != wantShared {
		t.Fatalf("legacy SharedRepoPath = %q, want resolved %q", repo.SharedRepoPath, wantShared)
	}
	if repo.WorkspaceName != "" {
		t.Fatalf("legacy WorkspaceName = %q, want empty", repo.WorkspaceName)
	}
}

func TestSharedRepositoryWorkspaces(t *testing.T) {
	ctx := testContext(t)
	store := openTestStore(t)
	root := t.TempDir()
	mainPath := mustMkdir(t, filepath.Join(root, "main"))
	sidePath := mustMkdir(t, filepath.Join(root, "side"))
	sharedPath := mustMkdir(t, filepath.Join(root, "shared-repo"))

	// Give the main workspace a real .jj/repo pointer so path resolution can
	// map an unregistered linked workspace back to this repository.
	if err := os.MkdirAll(filepath.Join(mainPath, ".jj"), 0o755); err != nil {
		t.Fatalf("mkdir main .jj: %v", err)
	}
	if err := os.Symlink(sharedPath, filepath.Join(mainPath, ".jj", "repo")); err != nil {
		t.Fatalf("symlink main repo pointer: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sidePath, ".jj"), 0o755); err != nil {
		t.Fatalf("mkdir side .jj: %v", err)
	}
	relPointer, err := filepath.Rel(filepath.Join(sidePath, ".jj"), sharedPath)
	if err != nil {
		t.Fatalf("relative pointer: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sidePath, ".jj", "repo"), []byte(relPointer+"\n"), 0o644); err != nil {
		t.Fatalf("write side repo pointer: %v", err)
	}

	mainRepo, err := store.CreateRepoWithIdentity(ctx, "main", mainPath, "", RepoIdentity{
		SharedRepoPath: sharedPath,
		WorkspaceName:  "default",
	})
	if err != nil {
		t.Fatalf("CreateRepoWithIdentity main: %v", err)
	}

	// An unregistered linked workspace path resolves to its registered repo.
	if got, err := store.FindRepoByIdentifier(ctx, filepath.Join(sidePath, "sub", "file.go")); err != nil {
		t.Fatalf("FindRepoByIdentifier(unregistered workspace path): %v", err)
	} else if got.ID != mainRepo.ID {
		t.Fatalf("FindRepoByIdentifier(unregistered workspace path) = %s, want main repo %s", got.ID, mainRepo.ID)
	}

	sideRepo, err := store.CreateRepoWithIdentity(ctx, "side", sidePath, "", RepoIdentity{
		SharedRepoPath: sharedPath,
		WorkspaceName:  "side",
	})
	if err != nil {
		t.Fatalf("CreateRepoWithIdentity side: %v", err)
	}
	if mainRepo.SharedRepoPath != sideRepo.SharedRepoPath {
		t.Fatalf("shared paths differ: %q vs %q", mainRepo.SharedRepoPath, sideRepo.SharedRepoPath)
	}

	thread := mustCreateThread(t, store, mainRepo.ID, "changeWS", "commitWS", "file.go", "shared comment")

	// Comments created from one workspace are visible through another.
	for _, repoID := range []string{mainRepo.ID, sideRepo.ID} {
		threads, err := store.ListThreads(ctx, ListThreadsFilter{RepoID: repoID, Status: "unresolved"})
		if err != nil {
			t.Fatalf("ListThreads(%s): %v", repoID, err)
		}
		if len(threads) != 1 || threads[0].ID != thread.ID {
			t.Fatalf("ListThreads(%s) = %+v, want shared thread %s", repoID, threads, thread.ID)
		}
		counts, err := store.UnresolvedCountsByChange(ctx, repoID)
		if err != nil {
			t.Fatalf("UnresolvedCountsByChange(%s): %v", repoID, err)
		}
		if counts["changeWS"] != 1 {
			t.Fatalf("counts(%s) = %#v, want changeWS:1", repoID, counts)
		}
	}

	repos, err := store.ListRepos(ctx)
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	for _, repo := range repos {
		if repo.UnresolvedCount != 1 {
			t.Errorf("repo %s unresolved_count = %d, want shared count 1", repo.Name, repo.UnresolvedCount)
		}
	}

	// Removing one workspace keeps shared comments and reassigns them.
	if err := store.DeleteRepo(ctx, mainRepo.ID); err != nil {
		t.Fatalf("DeleteRepo(main): %v", err)
	}
	remaining, err := store.GetThread(ctx, thread.ID)
	if err != nil {
		t.Fatalf("GetThread after deleting one workspace: %v", err)
	}
	if remaining.RepoID != sideRepo.ID {
		t.Fatalf("thread repo_id after reassignment = %s, want %s", remaining.RepoID, sideRepo.ID)
	}

	// Removing the last workspace deletes the shared comments.
	if err := store.DeleteRepo(ctx, sideRepo.ID); err != nil {
		t.Fatalf("DeleteRepo(side): %v", err)
	}
	if _, err := store.GetThread(ctx, thread.ID); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("GetThread after deleting last workspace error = %v, want ErrThreadNotFound", err)
	}
}
