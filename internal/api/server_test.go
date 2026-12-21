package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"redpen/internal/db"
	"redpen/internal/events"
	"redpen/internal/jj"
)

type testEnv struct {
	t         *testing.T
	server    *httptest.Server
	store     *db.Store
	jjClient  *jj.Client
	broker    *events.Broker
	repoDir   string
	initial   jj.Commit
	modified  jj.Commit
	jjBinPath string
}

func testJJBinary(t *testing.T) string {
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

func hasBookmark(commit jj.Commit, name string) bool {
	for _, bookmark := range commit.Bookmarks {
		if bookmark == name {
			return true
		}
	}
	return false
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	bin := testJJBinary(t)

	store, err := db.Open(filepath.Join(t.TempDir(), "redpen.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	jjClient := jj.NewClient(bin)
	broker := events.NewBroker()
	srv := NewServer(store, jjClient, broker)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	repoDir := t.TempDir()
	runJJ(t, bin, "", "git", "init", repoDir)
	runJJ(t, bin, repoDir, "config", "set", "--repo", "user.name", "Redpen Test")
	runJJ(t, bin, repoDir, "config", "set", "--repo", "user.email", "redpen@example.com")

	writeFile(t, repoDir, "a.txt", "one\ntwo\n")
	writeFile(t, repoDir, "b.txt", "keep\n")
	runJJ(t, bin, repoDir, "describe", "-m", "initial commit")
	initial, err := jjClient.Log(context.Background(), repoDir, "@", 1)
	if err != nil || len(initial) != 1 {
		t.Fatalf("load initial commit: %v (len=%d)", err, len(initial))
	}

	runJJ(t, bin, repoDir, "new", "-m", "modify and add")
	writeFile(t, repoDir, "a.txt", "one\nTWO\nthree\n")
	writeFile(t, repoDir, "new.txt", "brand new\n")
	runJJ(t, bin, repoDir, "describe", "-m", "modify and add")
	modified, err := jjClient.Log(context.Background(), repoDir, "@", 1)
	if err != nil || len(modified) != 1 {
		t.Fatalf("load modified commit: %v (len=%d)", err, len(modified))
	}

	return &testEnv{
		t:         t,
		server:    ts,
		store:     store,
		jjClient:  jjClient,
		broker:    broker,
		repoDir:   repoDir,
		initial:   initial[0],
		modified:  modified[0],
		jjBinPath: bin,
	}
}

func (e *testEnv) request(method, path string, body any) *http.Response {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("create request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

func decodeResponse[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer resp.Body.Close()
	var out T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response (status %d): %v", resp.StatusCode, err)
	}
	return out
}

func expectError(t *testing.T, resp *http.Response, wantStatus int) string {
	t.Helper()
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, wantStatus, body)
	}
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error response: %v; body: %s", err, body)
	}
	if strings.TrimSpace(payload.Error) == "" {
		t.Fatalf("error response has empty error message: %s", body)
	}
	return payload.Error
}

func (e *testEnv) registerRepo(name, defaultRevset string) repoResponse {
	e.t.Helper()
	resp := e.request(http.MethodPost, "/api/v1/repos", map[string]any{
		"path":           e.repoDir,
		"name":           name,
		"default_revset": defaultRevset,
	})
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		e.t.Fatalf("register repo status = %d; body: %s", resp.StatusCode, body)
	}
	return decodeResponse[repoResponse](e.t, resp)
}

func TestHealthAndCORS(t *testing.T) {
	env := setupTestEnv(t)

	resp := env.request(http.MethodGet, "/api/v1/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
	payload := decodeResponse[map[string]string](t, resp)
	if payload["status"] != "ok" {
		t.Fatalf("health payload = %v, want status ok", payload)
	}

	req, err := http.NewRequest(http.MethodOptions, env.server.URL+"/api/v1/repos", nil)
	if err != nil {
		t.Fatalf("create preflight request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	preflight, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight request: %v", err)
	}
	defer preflight.Body.Close()
	if preflight.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", preflight.StatusCode)
	}
	if got := preflight.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("Allow-Origin = %q, want localhost origin", got)
	}

	req, _ = http.NewRequest(http.MethodGet, env.server.URL+"/api/v1/health", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("CORS health request: %v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:5173" {
		t.Fatalf("Allow-Origin = %q, want 127.0.0.1 origin", got)
	}

	req, _ = http.NewRequest(http.MethodGet, env.server.URL+"/api/v1/health", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("non-local CORS request: %v", err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Allow-Origin = %q for non-local origin, want empty", got)
	}
}

func TestRepoCRUDAndValidation(t *testing.T) {
	env := setupTestEnv(t)

	// Non-jj path must be rejected with 400.
	nonJJ := t.TempDir()
	resp := env.request(http.MethodPost, "/api/v1/repos", map[string]any{"path": nonJJ})
	expectError(t, resp, http.StatusBadRequest)

	repo := env.registerRepo("test-repo", "all()")
	if repo.Name != "test-repo" || repo.DefaultRevset != "all()" {
		t.Fatalf("created repo = %+v", repo)
	}
	if !repo.Exists {
		t.Fatal("created repo exists = false, want true")
	}
	if repo.UnresolvedCount != 0 {
		t.Fatalf("created repo unresolved_count = %d, want 0", repo.UnresolvedCount)
	}
	resolvedDir, err := filepath.EvalSymlinks(env.repoDir)
	if err != nil {
		resolvedDir = env.repoDir
	}
	if repo.Path != resolvedDir {
		t.Fatalf("created repo path = %q, want canonical %q", repo.Path, resolvedDir)
	}

	// Duplicate path conflicts.
	resp = env.request(http.MethodPost, "/api/v1/repos", map[string]any{"path": env.repoDir, "name": "other"})
	expectError(t, resp, http.StatusConflict)

	// List repositories.
	resp = env.request(http.MethodGet, "/api/v1/repos", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list repos status = %d, want 200", resp.StatusCode)
	}
	list := decodeResponse[struct {
		Repos []repoResponse `json:"repos"`
	}](t, resp)
	if len(list.Repos) != 1 || list.Repos[0].ID != repo.ID {
		t.Fatalf("listed repos = %+v, want one with id %s", list.Repos, repo.ID)
	}

	// Update name and default revset.
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{
		"name":           "renamed",
		"default_revset": "@ | ancestors(@, 5)",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch repo status = %d, want 200", resp.StatusCode)
	}
	updated := decodeResponse[repoResponse](t, resp)
	if updated.Name != "renamed" || updated.DefaultRevset != "@ | ancestors(@, 5)" {
		t.Fatalf("updated repo = %+v", updated)
	}

	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{"name": "  "})
	expectError(t, resp, http.StatusBadRequest)

	// exists reflects the filesystem.
	if err := os.Rename(env.repoDir, env.repoDir+".missing"); err != nil {
		t.Fatalf("rename repo dir: %v", err)
	}
	resp = env.request(http.MethodGet, "/api/v1/repos", nil)
	list = decodeResponse[struct {
		Repos []repoResponse `json:"repos"`
	}](t, resp)
	if len(list.Repos) != 1 || list.Repos[0].Exists {
		t.Fatalf("repo after removing path exists = %+v, want exists=false", list.Repos)
	}
	if err := os.Rename(env.repoDir+".missing", env.repoDir); err != nil {
		t.Fatalf("restore repo dir: %v", err)
	}

	// Delete repository.
	resp = env.request(http.MethodDelete, "/api/v1/repos/"+repo.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete repo status = %d, want 204", resp.StatusCode)
	}
	resp = env.request(http.MethodDelete, "/api/v1/repos/"+repo.ID, nil)
	expectError(t, resp, http.StatusNotFound)

	resp = env.request(http.MethodGet, "/api/v1/repos", nil)
	list = decodeResponse[struct {
		Repos []repoResponse `json:"repos"`
	}](t, resp)
	if len(list.Repos) != 0 {
		t.Fatalf("repos after delete = %+v, want empty", list.Repos)
	}
}

func TestRepoUpdatePathDeleteCascadeAndEvents(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	thread := mustCreateThreadHTTP(t, env, repo.ID, env.modified.ChangeID, env.modified.CommitID)

	movedDir := t.TempDir()
	runJJ(t, env.jjBinPath, "", "git", "init", movedDir)
	canonicalMoved, err := filepath.EvalSymlinks(movedDir)
	if err != nil {
		canonicalMoved = movedDir
	}

	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	// Update name, default revset, and path through PATCH.
	resp := env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{
		"name":           "moved-repo",
		"path":           movedDir,
		"default_revset": "heads(all())",
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("patch repo path status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	updated := decodeResponse[repoResponse](t, resp)
	if updated.Name != "moved-repo" || updated.Path != canonicalMoved || updated.DefaultRevset != "heads(all())" {
		t.Fatalf("updated repo = %+v, want name=moved-repo path=%s revset=heads(all())", updated, canonicalMoved)
	}
	if !updated.Exists {
		t.Error("updated repo exists = false, want true")
	}
	evt := waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("update SSE event = %+v, want repo %s", evt, repo.ID)
	}

	// Existing threads survive a path edit.
	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/threads?status=all", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list threads after path update status = %d, want 200", resp.StatusCode)
	}
	listed := decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || listed.Threads[0].ID != thread.ID {
		t.Fatalf("threads after path update = %+v, want thread %s", listed.Threads, thread.ID)
	}

	// Invalid and empty paths are rejected without changing the repo.
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{"path": t.TempDir()})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{"path": "  "})
	expectError(t, resp, http.StatusBadRequest)

	// Duplicate path conflict returns 409.
	other := env.registerRepo("other-repo", "")
	createEvt := waitSSEEvent(t, eventCh, "repo_updated")
	if createEvt.RepoID != other.ID {
		t.Fatalf("create SSE event = %+v, want repo %s", createEvt, other.ID)
	}
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{"path": env.repoDir})
	expectError(t, resp, http.StatusConflict)
	// Duplicate name conflict returns 409.
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+repo.ID, map[string]any{"name": "other-repo"})
	expectError(t, resp, http.StatusConflict)

	if _, err := env.store.GetThread(context.Background(), thread.ID); err != nil {
		t.Fatalf("thread disappeared after failed edits: %v", err)
	}

	// Delete unregisters the repo, cascades threads, emits SSE, and leaves disk untouched.
	resp = env.request(http.MethodDelete, "/api/v1/repos/"+repo.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete repo status = %d, want 204", resp.StatusCode)
	}
	evt = waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("delete SSE event = %+v, want repo %s", evt, repo.ID)
	}
	if _, err := env.store.GetThread(context.Background(), thread.ID); !errors.Is(err, db.ErrThreadNotFound) {
		t.Fatalf("GetThread after repo delete error = %v, want ErrThreadNotFound", err)
	}
	if info, err := os.Stat(canonicalMoved); err != nil || !info.IsDir() {
		t.Fatalf("repository directory was modified by delete: info=%v err=%v", info, err)
	}
}

func mustCreateThreadHTTP(t *testing.T, env *testEnv, repoID, changeID, commitID string) db.ThreadWithComments {
	t.Helper()
	resp := env.request(http.MethodPost, "/api/v1/repos/"+repoID+"/threads", map[string]any{
		"change_id": changeID,
		"commit_id": commitID,
		"file_path": "a.txt",
		"side":      "new",
		"body":      "keep me across repo edits",
	})
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("create thread status = %d; body: %s", resp.StatusCode, body)
	}
	return decodeResponse[db.ThreadWithComments](t, resp)
}

func TestLogCommitAndDiff(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")

	// Create a thread on the modified commit so unresolved_count is enriched.
	threadResp := env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/threads", map[string]any{
		"change_id": env.modified.ChangeID,
		"commit_id": env.modified.CommitID,
		"file_path": "a.txt",
		"side":      "new",
		"body":      "Please adjust this line",
	})
	if threadResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(threadResp.Body)
		threadResp.Body.Close()
		t.Fatalf("create thread status = %d; body: %s", threadResp.StatusCode, body)
	}
	thread := decodeResponse[db.ThreadWithComments](t, threadResp)

	// GET /log uses the repo's default_revset.
	resp := env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/log", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("log status = %d, want 200", resp.StatusCode)
	}
	logResp := decodeResponse[struct {
		Commits []jj.Commit `json:"commits"`
	}](t, resp)
	if len(logResp.Commits) < 2 {
		t.Fatalf("log returned %d commits, want at least 2", len(logResp.Commits))
	}
	foundModified := false
	for _, commit := range logResp.Commits {
		if commit.ChangeID == env.modified.ChangeID {
			foundModified = true
			if commit.UnresolvedCount != 1 {
				t.Fatalf("modified commit unresolved_count = %d, want 1", commit.UnresolvedCount)
			}
		}
		if commit.ChangeID == env.initial.ChangeID && commit.UnresolvedCount != 0 {
			t.Fatalf("initial commit unresolved_count = %d, want 0", commit.UnresolvedCount)
		}
	}
	if !foundModified {
		t.Fatalf("log did not include modified commit %s", env.modified.ChangeID)
	}

	// Explicit revset + limit.
	resp = env.request(http.MethodGet, fmt.Sprintf("/api/v1/repos/%s/log?revset=%s&limit=1", repo.ID, "all()"), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("limited log status = %d, want 200", resp.StatusCode)
	}
	limited := decodeResponse[struct {
		Commits []jj.Commit `json:"commits"`
	}](t, resp)
	if len(limited.Commits) != 1 {
		t.Fatalf("limited log returned %d commits, want 1", len(limited.Commits))
	}

	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/log?limit=abc", nil)
	expectError(t, resp, http.StatusBadRequest)

	// GET /commits/{commitId}.
	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/commits/"+env.modified.CommitID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("commit info status = %d, want 200", resp.StatusCode)
	}
	commitResp := decodeResponse[struct {
		Commit          jj.Commit        `json:"commit"`
		Files           []jj.FileSummary `json:"files"`
		UnresolvedCount int              `json:"unresolved_count"`
		ResolvedCount   int              `json:"resolved_count"`
	}](t, resp)
	if commitResp.Commit.ChangeID != env.modified.ChangeID {
		t.Fatalf("commit change_id = %q, want %q", commitResp.Commit.ChangeID, env.modified.ChangeID)
	}
	if commitResp.UnresolvedCount != 1 || commitResp.ResolvedCount != 0 {
		t.Fatalf("commit counts = unresolved:%d resolved:%d, want 1/0",
			commitResp.UnresolvedCount, commitResp.ResolvedCount)
	}
	summary := make(map[string]jj.FileSummary, len(commitResp.Files))
	for _, f := range commitResp.Files {
		summary[f.Path] = f
	}
	if summary["a.txt"].Status != "modified" || summary["new.txt"].Status != "added" {
		t.Fatalf("commit file summary = %+v", commitResp.Files)
	}
	if thread.RepoID != repo.ID {
		t.Fatalf("thread repo id = %q, want %q", thread.RepoID, repo.ID)
	}

	// GET /commits/{commitId}/diff.
	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/commits/"+env.modified.CommitID+"/diff", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("commit diff status = %d, want 200", resp.StatusCode)
	}
	diffResp := decodeResponse[struct {
		Commit jj.Commit     `json:"commit"`
		Files  []jj.DiffFile `json:"files"`
	}](t, resp)
	if diffResp.Commit.CommitID != env.modified.CommitID {
		t.Fatalf("diff commit id = %q, want %q", diffResp.Commit.CommitID, env.modified.CommitID)
	}
	if len(diffResp.Files) != 2 {
		t.Fatalf("diff returned %d files, want 2", len(diffResp.Files))
	}

	// Filter diff by file and custom context.
	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/commits/"+env.modified.CommitID+"/diff?file=a.txt&context=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("filtered diff status = %d, want 200", resp.StatusCode)
	}
	filtered := decodeResponse[struct {
		Files []jj.DiffFile `json:"files"`
	}](t, resp)
	if len(filtered.Files) != 1 || filtered.Files[0].NewPath != "a.txt" {
		t.Fatalf("filtered diff files = %+v, want only a.txt", filtered.Files)
	}

	resp = env.request(http.MethodGet, "/api/v1/repos/"+repo.ID+"/commits/"+env.modified.CommitID+"/diff?context=bad", nil)
	expectError(t, resp, http.StatusBadRequest)
}

type jjWriteResponse struct {
	Output string `json:"output"`
}

func TestBookmarkEndpoints(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	bookmarksPath := "/api/v1/repos/" + repo.ID + "/bookmarks"

	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	resp := env.request(http.MethodPost, bookmarksPath, map[string]any{
		"name":     "api-bm",
		"revision": env.modified.ChangeID,
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("set bookmark status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	setResp := decodeResponse[jjWriteResponse](t, resp)
	if !strings.Contains(setResp.Output, "api-bm") {
		t.Errorf("set bookmark output = %q, want api-bm", setResp.Output)
	}
	evt := waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("bookmark SSE event = %+v, want repo %s", evt, repo.ID)
	}
	modified, err := env.jjClient.Log(context.Background(), env.repoDir, env.modified.ChangeID, 1)
	if err != nil || len(modified) != 1 {
		t.Fatalf("load modified commit: %v (len=%d)", err, len(modified))
	}
	if !hasBookmark(modified[0], "api-bm") {
		t.Fatalf("modified bookmarks = %v, want api-bm", modified[0].Bookmarks)
	}

	// Move the bookmark backwards with allow_backwards.
	resp = env.request(http.MethodPost, bookmarksPath, map[string]any{
		"name":            "api-bm",
		"revision":        env.initial.ChangeID,
		"allow_backwards": true,
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("move bookmark status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	moveResp := decodeResponse[jjWriteResponse](t, resp)
	if strings.TrimSpace(moveResp.Output) == "" {
		t.Error("move bookmark output is empty")
	}
	waitSSEEvent(t, eventCh, "repo_updated")
	initial, err := env.jjClient.Log(context.Background(), env.repoDir, env.initial.ChangeID, 1)
	if err != nil || len(initial) != 1 {
		t.Fatalf("load initial commit: %v (len=%d)", err, len(initial))
	}
	if !hasBookmark(initial[0], "api-bm") {
		t.Fatalf("initial bookmarks = %v, want api-bm", initial[0].Bookmarks)
	}

	resp = env.request(http.MethodDelete, bookmarksPath+"/api-bm", nil)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("delete bookmark status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	deleteResp := decodeResponse[jjWriteResponse](t, resp)
	_ = deleteResp
	evt = waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("delete bookmark SSE event = %+v, want repo %s", evt, repo.ID)
	}
	initial, err = env.jjClient.Log(context.Background(), env.repoDir, env.initial.ChangeID, 1)
	if err != nil || len(initial) != 1 {
		t.Fatalf("load initial commit after delete: %v (len=%d)", err, len(initial))
	}
	if hasBookmark(initial[0], "api-bm") {
		t.Fatalf("initial still has api-bm after delete: %v", initial[0].Bookmarks)
	}

	// Validation errors return 400.
	resp = env.request(http.MethodPost, bookmarksPath, map[string]any{"name": "", "revision": "@"})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPost, bookmarksPath, map[string]any{"name": "ok", "revision": "-bad"})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodDelete, "/api/v1/repos/missing/bookmarks/name", nil)
	expectError(t, resp, http.StatusNotFound)
}

func TestSquashEndpoint(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")

	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	resp := env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/squash", map[string]any{
		"revision": env.modified.ChangeID,
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("squash status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	squashResp := decodeResponse[jjWriteResponse](t, resp)
	_ = squashResp
	evt := waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("squash SSE event = %+v, want repo %s", evt, repo.ID)
	}

	commits, err := env.jjClient.Log(context.Background(), env.repoDir, "all()", 10)
	if err != nil {
		t.Fatalf("Log(all()) after squash: %v", err)
	}
	var parentCommit jj.Commit
	found := false
	for _, commit := range commits {
		if strings.Contains(commit.Description, "initial commit") {
			parentCommit = commit
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("initial commit not found after squash: %+v", commits)
	}
	_, files, err := env.jjClient.CommitInfo(context.Background(), env.repoDir, parentCommit.CommitID)
	if err != nil {
		t.Fatalf("CommitInfo(initial) after squash: %v", err)
	}
	paths := make(map[string]bool, len(files))
	for _, f := range files {
		paths[f.Path] = true
	}
	if !paths["new.txt"] {
		t.Fatalf("squashed parent files = %+v, want new.txt", files)
	}

	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/squash", map[string]any{})
	expectError(t, resp, http.StatusBadRequest)
}

func TestDescribeEndpoint(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	runJJ(t, env.jjBinPath, env.repoDir, "describe", "-r", env.modified.ChangeID, "-m", "old title\n\nimportant body")

	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	resp := env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision": env.modified.ChangeID,
		"title":    "new title",
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("describe status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	decodeResponse[jjWriteResponse](t, resp)
	evt := waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("describe SSE event = %+v, want repo %s", evt, repo.ID)
	}

	commits, err := env.jjClient.Log(context.Background(), env.repoDir, env.modified.ChangeID, 1)
	if err != nil || len(commits) != 1 {
		t.Fatalf("Log after describe: %v (len=%d)", err, len(commits))
	}
	if !strings.Contains(commits[0].Description, "new title") ||
		!strings.Contains(commits[0].Description, "important body") ||
		strings.Contains(commits[0].Description, "old title") {
		t.Fatalf("description after title edit = %q", commits[0].Description)
	}

	// Full description update.
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision":    env.initial.ChangeID,
		"description": "replaced description",
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("describe full status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	decodeResponse[jjWriteResponse](t, resp)
	waitSSEEvent(t, eventCh, "repo_updated")
	initial, err := env.jjClient.Log(context.Background(), env.repoDir, env.initial.ChangeID, 1)
	if err != nil || len(initial) != 1 {
		t.Fatalf("Log initial after describe: %v (len=%d)", err, len(initial))
	}
	if !strings.Contains(initial[0].Description, "replaced description") {
		t.Fatalf("initial description = %q", initial[0].Description)
	}

	// Validation errors.
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision": env.modified.ChangeID,
	})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision":    env.modified.ChangeID,
		"title":       "x",
		"description": "y",
	})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision": env.modified.ChangeID,
		"title":    "  ",
	})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/describe", map[string]any{
		"revision": "-bad",
		"title":    "x",
	})
	expectError(t, resp, http.StatusBadRequest)
}

func TestGitEndpoints(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	bare := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, "", "init", "--bare", "--initial-branch=main", bare)
	runJJ(t, env.jjBinPath, env.repoDir, "git", "remote", "add", "origin", bare)
	runJJ(t, env.jjBinPath, env.repoDir, "bookmark", "set", "main", "-r", env.initial.ChangeID)

	// Pushing by change_id alone is rejected instead of creating push-* bookmarks.
	resp := env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/git/push", map[string]any{
		"change_id": env.modified.ChangeID,
		"remote":    "origin",
	})
	expectError(t, resp, http.StatusBadRequest)
	modifiedAfterRejectedPush, err := env.jjClient.Log(context.Background(), env.repoDir, env.modified.ChangeID, 1)
	if err != nil || len(modifiedAfterRejectedPush) != 1 {
		t.Fatalf("Log modified after rejected push: %v (len=%d)", err, len(modifiedAfterRejectedPush))
	}
	for _, name := range modifiedAfterRejectedPush[0].Bookmarks {
		if strings.HasPrefix(name, "push-") {
			t.Fatalf("rejected push created generated bookmark %q", name)
		}
	}

	// POST /git/push
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/git/push", map[string]any{
		"bookmark":  "main",
		"remote":    "origin",
		"allow_new": true,
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("git push status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	pushResp := decodeResponse[jjWriteResponse](t, resp)
	if strings.TrimSpace(pushResp.Output) == "" {
		t.Error("git push output is empty")
	}
	evt := waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("git push SSE event = %+v, want repo %s", evt, repo.ID)
	}
	if ref := runGit(t, "", "--git-dir", bare, "rev-parse", "refs/heads/main"); ref == "" {
		t.Fatal("remote main ref is empty after push")
	}

	// Add a commit to the bare remote through a regular git clone.
	gitWork := filepath.Join(t.TempDir(), "work")
	runGit(t, "", "clone", "-q", bare, gitWork)
	runGit(t, gitWork, "config", "user.name", "Remote User")
	runGit(t, gitWork, "config", "user.email", "remote@example.com")
	writeFile(t, gitWork, "remote.txt", "from remote\n")
	runGit(t, gitWork, "add", "remote.txt")
	runGit(t, gitWork, "commit", "-q", "-m", "remote change")
	runGit(t, gitWork, "push", "-q", "origin", "HEAD:main")

	// POST /git/fetch with an empty body (remote is optional).
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/git/fetch", nil)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("git fetch status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	fetchResp := decodeResponse[jjWriteResponse](t, resp)
	if strings.TrimSpace(fetchResp.Output) == "" {
		t.Error("git fetch output is empty")
	}
	evt = waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("git fetch SSE event = %+v, want repo %s", evt, repo.ID)
	}
	commits, err := env.jjClient.Log(context.Background(), env.repoDir, "all()", 20)
	if err != nil {
		t.Fatalf("Log(all()) after fetch: %v", err)
	}
	foundRemote := false
	for _, commit := range commits {
		if strings.Contains(commit.Description, "remote change") {
			foundRemote = true
			break
		}
	}
	if !foundRemote {
		t.Fatalf("fetched commit not found in log: %+v", commits)
	}

	// POST /git/pull
	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/git/pull", map[string]any{
		"remote": "origin",
	})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("git pull status = %d, want 200; body: %s", resp.StatusCode, body)
	}
	pullResp := decodeResponse[jjWriteResponse](t, resp)
	if strings.TrimSpace(pullResp.Output) == "" {
		t.Error("git pull output is empty")
	}
	evt = waitSSEEvent(t, eventCh, "repo_updated")
	if evt.RepoID != repo.ID {
		t.Fatalf("git pull SSE event = %+v, want repo %s", evt, repo.ID)
	}
	parentCommits, err := env.jjClient.Log(context.Background(), env.repoDir, "@-", 1)
	if err != nil || len(parentCommits) != 1 {
		t.Fatalf("Log(@-) after pull: %v (len=%d)", err, len(parentCommits))
	}
	if !strings.Contains(parentCommits[0].Description, "remote change") {
		t.Errorf("working copy parent after pull = %q, want remote change", parentCommits[0].Description)
	}

	resp = env.request(http.MethodPost, "/api/v1/repos/"+repo.ID+"/git/fetch", map[string]any{"remote": "--bad"})
	expectError(t, resp, http.StatusBadRequest)
}

func TestThreadLifecycle(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	threadsPath := "/api/v1/repos/" + repo.ID + "/threads"

	// Create thread; author defaults should be applied.
	resp := env.request(http.MethodPost, threadsPath, map[string]any{
		"change_id":    env.modified.ChangeID,
		"commit_id":    env.modified.CommitID,
		"file_path":    "a.txt",
		"side":         "new",
		"start_line":   2,
		"end_line":     2,
		"line_snippet": "TWO",
		"body":         "This needs a fix",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create thread status = %d, want 201", resp.StatusCode)
	}
	thread := decodeResponse[db.ThreadWithComments](t, resp)
	if thread.Status != "unresolved" || thread.Side != "new" {
		t.Fatalf("created thread = %+v", thread)
	}
	if thread.StartLine == nil || *thread.StartLine != 2 || thread.EndLine == nil || *thread.EndLine != 2 {
		t.Fatalf("created thread line range = %v..%v, want 2..2", thread.StartLine, thread.EndLine)
	}
	if len(thread.Comments) != 1 {
		t.Fatalf("created thread has %d comments, want 1", len(thread.Comments))
	}
	initialComment := thread.Comments[0]
	if initialComment.AuthorType != "user" || initialComment.AuthorName != "user" {
		t.Fatalf("default author = %q/%q, want user/user", initialComment.AuthorType, initialComment.AuthorName)
	}

	// Validation errors.
	resp = env.request(http.MethodPost, threadsPath, map[string]any{
		"change_id": env.modified.ChangeID,
		"commit_id": env.modified.CommitID,
		"body":      "ok",
		"side":      "bogus",
	})
	expectError(t, resp, http.StatusBadRequest)
	resp = env.request(http.MethodPost, threadsPath, map[string]any{
		"change_id": env.modified.ChangeID,
		"commit_id": env.modified.CommitID,
		"body":      "",
	})
	expectError(t, resp, http.StatusBadRequest)

	// List threads with filters.
	resp = env.request(http.MethodGet, threadsPath+"?change_id="+env.modified.ChangeID+"&status=unresolved", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list threads status = %d, want 200", resp.StatusCode)
	}
	listed := decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || listed.Threads[0].ID != thread.ID {
		t.Fatalf("unresolved threads = %+v, want thread %s", listed.Threads, thread.ID)
	}
	resp = env.request(http.MethodGet, threadsPath+"?status=resolved", nil)
	listed = decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 0 {
		t.Fatalf("resolved threads = %+v, want empty", listed.Threads)
	}
	resp = env.request(http.MethodGet, threadsPath+"?status=invalid", nil)
	expectError(t, resp, http.StatusBadRequest)

	// Add reply.
	resp = env.request(http.MethodPost, "/api/v1/threads/"+thread.ID+"/replies", map[string]any{
		"body":        "I will fix it",
		"author_type": "agent",
		"author_name": "opencode",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add reply status = %d, want 201", resp.StatusCode)
	}
	replied := decodeResponse[db.ThreadWithComments](t, resp)
	if len(replied.Comments) != 2 {
		t.Fatalf("thread after reply has %d comments, want 2", len(replied.Comments))
	}
	reply := replied.Comments[1]
	if reply.AuthorType != "agent" || reply.AuthorName != "opencode" || reply.Body != "I will fix it" {
		t.Fatalf("reply = %+v", reply)
	}

	// Resolve thread.
	resp = env.request(http.MethodPatch, "/api/v1/threads/"+thread.ID, map[string]any{
		"status":      "resolved",
		"resolved_by": "opencode",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve thread status = %d, want 200", resp.StatusCode)
	}
	resolved := decodeResponse[db.ThreadWithComments](t, resp)
	if resolved.Status != "resolved" || resolved.ResolvedBy != "opencode" || resolved.ResolvedAt == nil {
		t.Fatalf("resolved thread = %+v", resolved)
	}

	resp = env.request(http.MethodGet, threadsPath+"?status=resolved", nil)
	listed = decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || listed.Threads[0].ID != thread.ID {
		t.Fatalf("resolved threads = %+v, want thread %s", listed.Threads, thread.ID)
	}

	// Reopen thread.
	resp = env.request(http.MethodPatch, "/api/v1/threads/"+thread.ID, map[string]any{"status": "unresolved"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reopen thread status = %d, want 200", resp.StatusCode)
	}
	reopened := decodeResponse[db.ThreadWithComments](t, resp)
	if reopened.Status != "unresolved" || reopened.ResolvedBy != "" || reopened.ResolvedAt != nil {
		t.Fatalf("reopened thread = %+v", reopened)
	}

	resp = env.request(http.MethodPatch, "/api/v1/threads/"+thread.ID, map[string]any{"status": "invalid"})
	expectError(t, resp, http.StatusBadRequest)

	// Edit comment.
	resp = env.request(http.MethodPatch, "/api/v1/comments/"+reply.ID, map[string]any{"body": "Fixed in the next commit"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit comment status = %d, want 200", resp.StatusCode)
	}
	edited := decodeResponse[db.Comment](t, resp)
	if edited.Body != "Fixed in the next commit" {
		t.Fatalf("edited comment body = %q", edited.Body)
	}
	resp = env.request(http.MethodGet, threadsPath+"?status=all", nil)
	listed = decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || len(listed.Threads[0].Comments) != 2 ||
		listed.Threads[0].Comments[1].Body != "Fixed in the next commit" {
		t.Fatalf("thread after comment edit = %+v", listed.Threads)
	}

	// Delete reply comment.
	resp = env.request(http.MethodDelete, "/api/v1/comments/"+reply.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete reply status = %d, want 204", resp.StatusCode)
	}

	// Deleting the last remaining comment is rejected.
	resp = env.request(http.MethodDelete, "/api/v1/comments/"+initialComment.ID, nil)
	expectError(t, resp, http.StatusBadRequest)

	// Delete thread.
	resp = env.request(http.MethodDelete, "/api/v1/threads/"+thread.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete thread status = %d, want 204", resp.StatusCode)
	}
	resp = env.request(http.MethodGet, threadsPath, nil)
	listed = decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 0 {
		t.Fatalf("threads after delete = %+v, want empty", listed.Threads)
	}
	resp = env.request(http.MethodDelete, "/api/v1/threads/"+thread.ID, nil)
	expectError(t, resp, http.StatusNotFound)
}

type sseEvent struct {
	Type string
	Data string
}

func startSSE(t *testing.T, baseURL string) (<-chan sseEvent, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/events", nil)
	if err != nil {
		cancel()
		t.Fatalf("create SSE request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("connect SSE: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		resp.Body.Close()
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		cancel()
		resp.Body.Close()
		t.Fatalf("SSE Content-Type = %q, want text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		cancel()
		resp.Body.Close()
		t.Fatalf("SSE Cache-Control = %q, want no-cache", cc)
	}

	ch := make(chan sseEvent, 32)
	go func() {
		defer resp.Body.Close()
		defer close(ch)
		scanner := bufio.NewScanner(resp.Body)
		var eventType string
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				eventType = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			case strings.HasPrefix(line, "data: "):
				data := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
				ch <- sseEvent{Type: eventType, Data: data}
				eventType = ""
			}
		}
	}()
	return ch, cancel
}

func waitSSEEvent(t *testing.T, ch <-chan sseEvent, wantType string) events.Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("SSE stream closed while waiting for %q", wantType)
			}
			if ev.Type != wantType {
				continue
			}
			var decoded events.Event
			if err := json.Unmarshal([]byte(ev.Data), &decoded); err != nil {
				t.Fatalf("decode SSE event data %q: %v", ev.Data, err)
			}
			return decoded
		case <-timeout:
			t.Fatalf("timed out waiting for SSE event %q", wantType)
		}
	}
}

func TestSSEEvents(t *testing.T) {
	env := setupTestEnv(t)
	repo := env.registerRepo("test-repo", "all()")
	threadsPath := "/api/v1/repos/" + repo.ID + "/threads"

	eventCh, cancel := startSSE(t, env.server.URL)
	defer cancel()

	// thread_created
	resp := env.request(http.MethodPost, threadsPath, map[string]any{
		"change_id": env.modified.ChangeID,
		"commit_id": env.modified.CommitID,
		"file_path": "a.txt",
		"side":      "new",
		"body":      "SSE thread",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create thread status = %d, want 201", resp.StatusCode)
	}
	thread := decodeResponse[db.ThreadWithComments](t, resp)
	createdEvt := waitSSEEvent(t, eventCh, "thread_created")
	if createdEvt.RepoID != repo.ID || createdEvt.ThreadID != thread.ID || createdEvt.ChangeID != env.modified.ChangeID {
		t.Fatalf("thread_created event = %+v", createdEvt)
	}

	// comment_added
	resp = env.request(http.MethodPost, "/api/v1/threads/"+thread.ID+"/replies", map[string]any{
		"body":        "reply for SSE",
		"author_type": "agent",
		"author_name": "opencode",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add reply status = %d, want 201", resp.StatusCode)
	}
	replyThread := decodeResponse[db.ThreadWithComments](t, resp)
	addedEvt := waitSSEEvent(t, eventCh, "comment_added")
	if addedEvt.RepoID != repo.ID || addedEvt.ThreadID != thread.ID || addedEvt.ChangeID != env.modified.ChangeID {
		t.Fatalf("comment_added event = %+v", addedEvt)
	}
	if len(replyThread.Comments) != 2 {
		t.Fatalf("reply thread comments = %d, want 2", len(replyThread.Comments))
	}

	// thread_updated
	resp = env.request(http.MethodPatch, "/api/v1/threads/"+thread.ID, map[string]any{
		"status":      "resolved",
		"resolved_by": "opencode",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve thread status = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()
	updatedEvt := waitSSEEvent(t, eventCh, "thread_updated")
	if updatedEvt.ThreadID != thread.ID || updatedEvt.RepoID != repo.ID || updatedEvt.ChangeID != env.modified.ChangeID {
		t.Fatalf("thread_updated event = %+v", updatedEvt)
	}

	// thread_deleted
	resp = env.request(http.MethodDelete, "/api/v1/threads/"+thread.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete thread status = %d, want 204", resp.StatusCode)
	}
	deletedEvt := waitSSEEvent(t, eventCh, "thread_deleted")
	if deletedEvt.ThreadID != thread.ID || deletedEvt.RepoID != repo.ID {
		t.Fatalf("thread_deleted event = %+v", deletedEvt)
	}
}

func TestStaticSPAFallback(t *testing.T) {
	staticFS := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte(`<!doctype html><html><head><title>Redpen</title></head><body><div id="app"></div></body></html>`),
		},
		"assets/app.js": &fstest.MapFile{
			Data: []byte(`console.log("redpen")`),
		},
	}

	srv := NewServer(nil, nil, events.NewBroker())
	srv.SetStaticFS(staticFS)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	for _, route := range []string{"/", "/some/spa/route"} {
		resp, err := http.Get(ts.URL + route)
		if err != nil {
			t.Fatalf("GET %s: %v", route, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200; body: %s", route, resp.StatusCode, body)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s Content-Type = %q, want text/html", route, ct)
		}
		if !strings.Contains(string(body), "<title>Redpen</title>") {
			t.Fatalf("GET %s did not serve index.html; body: %s", route, body)
		}
	}

	// Real assets are served directly rather than falling back to index.html.
	resp, err := http.Get(ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatalf("GET asset: %v", err)
	}
	assetBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(assetBody), "console.log") {
		t.Fatalf("GET asset status = %d, body = %s", resp.StatusCode, assetBody)
	}

	// Unknown API routes must return a JSON 404, not the SPA index.
	resp, err = http.Get(ts.URL + "/api/v1/nonexistent")
	if err != nil {
		t.Fatalf("GET unknown API route: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown API status = %d, want 404", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("unknown API Content-Type = %q, want application/json", ct)
	}
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode unknown API response: %v", err)
	}
	if strings.TrimSpace(payload.Error) == "" {
		t.Fatal("unknown API response has empty error message")
	}
}

func TestWorkspaceRegistrationsShareReviewData(t *testing.T) {
	env := setupTestEnv(t)
	sideDir := filepath.Join(t.TempDir(), "side")
	runJJ(t, env.jjBinPath, env.repoDir, "workspace", "add", sideDir)

	mainRepo := env.registerRepo("test-main", "all()")
	resp := env.request(http.MethodPost, "/api/v1/repos", map[string]any{
		"path":           sideDir,
		"name":           "test-side",
		"default_revset": "all()",
	})
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("register side workspace status = %d; body: %s", resp.StatusCode, body)
	}
	sideRepo := decodeResponse[repoResponse](t, resp)

	if mainRepo.SharedRepoPath == "" || mainRepo.SharedRepoPath != sideRepo.SharedRepoPath {
		t.Fatalf("shared_repo_path = %q and %q, want equal non-empty", mainRepo.SharedRepoPath, sideRepo.SharedRepoPath)
	}
	if mainRepo.WorkspaceName != "default" {
		t.Errorf("main workspace_name = %q, want default", mainRepo.WorkspaceName)
	}
	if sideRepo.WorkspaceName != "side" {
		t.Errorf("side workspace_name = %q, want side", sideRepo.WorkspaceName)
	}
	if sideRepo.Path == mainRepo.Path {
		t.Fatalf("side workspace path = %q, want distinct path", sideRepo.Path)
	}

	// Metadata-only edits keep the shared repository identity.
	resp = env.request(http.MethodPatch, "/api/v1/repos/"+mainRepo.ID, map[string]any{"name": "renamed-main"})
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("rename main status = %d; body: %s", resp.StatusCode, body)
	}
	renamed := decodeResponse[repoResponse](t, resp)
	if renamed.SharedRepoPath != mainRepo.SharedRepoPath || renamed.WorkspaceName != "default" {
		t.Fatalf("renamed repo identity = %q/%q, want preserved", renamed.SharedRepoPath, renamed.WorkspaceName)
	}

	// Create a thread from the main workspace and read it from the side workspace.
	thread := mustCreateThreadHTTP(t, env, mainRepo.ID, env.modified.ChangeID, env.modified.CommitID)
	resp = env.request(http.MethodGet, "/api/v1/repos/"+sideRepo.ID+"/threads?status=all", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list side threads status = %d, want 200", resp.StatusCode)
	}
	listed := decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || listed.Threads[0].ID != thread.ID {
		t.Fatalf("side threads = %+v, want shared thread %s", listed.Threads, thread.ID)
	}

	// Both registrations report the shared unresolved count.
	resp = env.request(http.MethodGet, "/api/v1/repos", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list repos status = %d, want 200", resp.StatusCode)
	}
	repos := decodeResponse[struct {
		Repos []repoResponse `json:"repos"`
	}](t, resp)
	if len(repos.Repos) != 2 {
		t.Fatalf("listed repos = %d, want 2", len(repos.Repos))
	}
	for _, repo := range repos.Repos {
		if repo.UnresolvedCount != 1 {
			t.Errorf("repo %s unresolved_count = %d, want 1", repo.Name, repo.UnresolvedCount)
		}
	}

	// Log output carries workspace labels for working-copy commits.
	resp = env.request(http.MethodGet, "/api/v1/repos/"+sideRepo.ID+"/log?revset=all()", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("side log status = %d, want 200", resp.StatusCode)
	}
	logResp := decodeResponse[struct {
		Commits []jj.Commit `json:"commits"`
	}](t, resp)
	foundLabeledSide := false
	for _, commit := range logResp.Commits {
		for _, ws := range commit.WorkingCopies {
			if ws == "side" || ws == "default" {
				foundLabeledSide = true
			}
		}
	}
	if !foundLabeledSide {
		t.Fatalf("log commits missing workspace working-copy labels: %+v", logResp.Commits)
	}

	// Deleting the main registration keeps the thread via the side workspace.
	resp = env.request(http.MethodDelete, "/api/v1/repos/"+mainRepo.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete main repo status = %d, want 204", resp.StatusCode)
	}
	resp = env.request(http.MethodGet, "/api/v1/repos/"+sideRepo.ID+"/threads?status=all", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list side threads after main delete status = %d, want 200", resp.StatusCode)
	}
	listed = decodeResponse[struct {
		Threads []db.ThreadWithComments `json:"threads"`
	}](t, resp)
	if len(listed.Threads) != 1 || listed.Threads[0].ID != thread.ID {
		t.Fatalf("side threads after main delete = %+v, want preserved thread %s", listed.Threads, thread.ID)
	}

	// Deleting the last registration removes the shared thread.
	resp = env.request(http.MethodDelete, "/api/v1/repos/"+sideRepo.ID, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete side repo status = %d, want 204", resp.StatusCode)
	}
	if _, err := env.store.GetThread(context.Background(), thread.ID); !errors.Is(err, db.ErrThreadNotFound) {
		t.Fatalf("GetThread after last workspace delete error = %v, want ErrThreadNotFound", err)
	}
}
