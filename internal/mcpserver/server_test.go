package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"redpen/internal/db"
	"redpen/internal/events"
)

type testEnv struct {
	t      *testing.T
	store  *db.Store
	broker *events.Broker
	srv    *Server
	sess   *mcp.ClientSession

	root string

	repoA    *db.Repository
	repoB    *db.Repository
	repoGone *db.Repository

	threadA        *db.ThreadWithComments
	threadResolved *db.ThreadWithComments
	threadB        *db.ThreadWithComments
}

func intPtr(v int) *int { return &v }

func setupEnv(t *testing.T, transport string) *testEnv {
	t.Helper()

	root := t.TempDir()
	repoADir := filepath.Join(root, "redpen")
	repoBDir := filepath.Join(root, "other")
	repoGoneDir := filepath.Join(root, "gone")
	// A sibling whose name is a prefix of "redpen" must never match redpen.
	for _, dir := range []string{
		repoADir,
		repoBDir,
		repoGoneDir,
		filepath.Join(root, "red"),
		filepath.Join(repoADir, "sub", "dir"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	store, err := db.Open(filepath.Join(root, "redpen.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	broker := events.NewBroker()
	srv := New(store, broker)

	var clientTransport mcp.Transport
	switch transport {
	case "inmemory":
		serverTransport, ct := mcp.NewInMemoryTransports()
		clientTransport = ct
		serverCtx, cancelServer := context.WithCancel(context.Background())
		t.Cleanup(cancelServer)
		go func() {
			_ = srv.mcp.Run(serverCtx, serverTransport)
		}()
	case "http":
		mux := http.NewServeMux()
		mux.Handle("/mcp", srv.HTTPHandler())
		ts := httptest.NewServer(mux)
		t.Cleanup(ts.Close)
		clientTransport = &mcp.StreamableClientTransport{
			Endpoint:             ts.URL + "/mcp",
			MaxRetries:           -1,
			DisableStandaloneSSE: true,
		}
	default:
		t.Fatalf("unknown transport %q", transport)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "redpen-test-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP client (%s): %v", transport, err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	ctx := context.Background()
	repoA, err := store.CreateRepo(ctx, "redpen", repoADir, "")
	if err != nil {
		t.Fatalf("create repo A: %v", err)
	}
	repoB, err := store.CreateRepo(ctx, "other", repoBDir, "")
	if err != nil {
		t.Fatalf("create repo B: %v", err)
	}
	repoGone, err := store.CreateRepo(ctx, "gone", repoGoneDir, "")
	if err != nil {
		t.Fatalf("create repo gone: %v", err)
	}
	// Remove the directory after registration so `exists` is false.
	if err := os.RemoveAll(repoGoneDir); err != nil {
		t.Fatalf("remove gone dir: %v", err)
	}

	threadA, err := store.CreateThread(ctx, db.CreateThreadInput{
		RepoID:      repoA.ID,
		ChangeID:    "vlvsquroabcdef",
		CommitID:    "113f234dabcd",
		FilePath:    "internal/jj/client.go",
		Side:        "new",
		StartLine:   intPtr(42),
		EndLine:     intPtr(45),
		LineSnippet: "cmd := exec.CommandContext(ctx, ...)",
		Body:        "Please pass --ignore-working-copy here so we don't lock the repo.",
		AuthorType:  "user",
		AuthorName:  "user",
	})
	if err != nil {
		t.Fatalf("create thread A: %v", err)
	}

	threadResolved, err := store.CreateThread(ctx, db.CreateThreadInput{
		RepoID:     repoA.ID,
		ChangeID:   "resolvedchange1234",
		CommitID:   "deadbeef5678",
		FilePath:   "a.txt",
		Side:       "file",
		Body:       "This comment is already resolved.",
		AuthorType: "user",
		AuthorName: "user",
	})
	if err != nil {
		t.Fatalf("create resolved thread: %v", err)
	}
	threadResolved, err = store.SetThreadStatus(ctx, threadResolved.ID, "resolved", "user")
	if err != nil {
		t.Fatalf("resolve thread: %v", err)
	}

	threadB, err := store.CreateThread(ctx, db.CreateThreadInput{
		RepoID:      repoB.ID,
		ChangeID:    "otherchange9999",
		CommitID:    "cafe1234babe",
		FilePath:    "other.go",
		Side:        "old",
		StartLine:   intPtr(7),
		EndLine:     intPtr(7),
		LineSnippet: "x := 1",
		Body:        "Unresolved comment in another repository.",
		AuthorType:  "user",
		AuthorName:  "user",
	})
	if err != nil {
		t.Fatalf("create thread B: %v", err)
	}

	return &testEnv{
		t:              t,
		store:          store,
		broker:         broker,
		srv:            srv,
		sess:           sess,
		root:           root,
		repoA:          repoA,
		repoB:          repoB,
		repoGone:       repoGone,
		threadA:        threadA,
		threadResolved: threadResolved,
		threadB:        threadB,
	}
}

func callTool(t *testing.T, sess *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%q): %v", name, err)
	}
	return res
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var parts []string
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	if len(parts) == 0 {
		t.Fatalf("tool result has no text content: %+v", res.Content)
	}
	return strings.Join(parts, "\n")
}

func callToolOK[T any](t *testing.T, sess *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	res := callTool(t, sess, name, args)
	text := resultText(t, res)
	if res.IsError {
		t.Fatalf("tool %q returned error: %s", name, text)
	}
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode %s output %q: %v", name, text, err)
	}
	return out
}

func callToolExpectError(t *testing.T, sess *mcp.ClientSession, name string, args map[string]any, wantSubstr string) error {
	t.Helper()
	res := callTool(t, sess, name, args)
	if !res.IsError {
		t.Fatalf("tool %q expected error, got: %s", name, resultText(t, res))
	}
	text := resultText(t, res)
	if !strings.Contains(text, wantSubstr) {
		t.Fatalf("tool %q error = %q, want substring %q", name, text, wantSubstr)
	}
	return res.GetError()
}

func expectEvent(t *testing.T, ch <-chan events.Event, wantType, wantThreadID string) events.Event {
	t.Helper()
	select {
	case evt := <-ch:
		if evt.Type != wantType {
			t.Fatalf("event type = %q, want %q (event=%+v)", evt.Type, wantType, evt)
		}
		if evt.ThreadID != wantThreadID {
			t.Fatalf("event thread_id = %q, want %q (event=%+v)", evt.ThreadID, wantThreadID, evt)
		}
		return evt
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for SSE event %q for thread %s", wantType, wantThreadID)
		return events.Event{}
	}
}

func expectNoEvent(t *testing.T, ch <-chan events.Event) {
	t.Helper()
	select {
	case evt := <-ch:
		t.Fatalf("unexpected SSE event: %+v", evt)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestToolsInMemory(t *testing.T) { runToolSuite(t, "inmemory") }

func TestToolsHTTP(t *testing.T) { runToolSuite(t, "http") }

func runToolSuite(t *testing.T, transport string) {
	t.Run("list_tools", func(t *testing.T) {
		env := setupEnv(t, transport)
		res, err := env.sess.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatalf("ListTools: %v", err)
		}
		got := make(map[string]bool)
		for _, tool := range res.Tools {
			got[tool.Name] = true
			if tool.Description == "" {
				t.Errorf("tool %s has empty description", tool.Name)
			}
		}
		for _, name := range []string{
			"list_repositories",
			"list_unresolved_comments",
			"reply_to_comment",
			"resolve_comment",
		} {
			if !got[name] {
				t.Errorf("tool %q not registered; got %v", name, got)
			}
		}
	})

	t.Run("list_repositories", func(t *testing.T) {
		env := setupEnv(t, transport)

		all := callToolOK[[]repositoryInfo](t, env.sess, "list_repositories", map[string]any{})
		if len(all) != 3 {
			t.Fatalf("list_repositories() returned %d repos, want 3: %+v", len(all), all)
		}
		byName := make(map[string]repositoryInfo)
		for _, repo := range all {
			byName[repo.Name] = repo
		}
		if r := byName["redpen"]; r.ID != env.repoA.ID || r.Path != env.repoA.Path || r.UnresolvedCount != 1 || !r.Exists {
			t.Errorf("redpen entry = %+v, want id=%s path=%s unresolved=1 exists=true", r, env.repoA.ID, env.repoA.Path)
		}
		if r := byName["other"]; r.ID != env.repoB.ID || r.Path != env.repoB.Path || r.UnresolvedCount != 1 || !r.Exists {
			t.Errorf("other entry = %+v, want id=%s path=%s unresolved=1 exists=true", r, env.repoB.ID, env.repoB.Path)
		}
		if r := byName["gone"]; r.ID != env.repoGone.ID || r.UnresolvedCount != 0 || r.Exists {
			t.Errorf("gone entry = %+v, want id=%s unresolved=0 exists=false", r, env.repoGone.ID)
		}

		exact := callToolOK[[]repositoryInfo](t, env.sess, "list_repositories", map[string]any{
			"path": env.repoA.Path,
		})
		if len(exact) != 1 || exact[0].ID != env.repoA.ID {
			t.Fatalf("exact path lookup = %+v, want only redpen", exact)
		}

		subdir := callToolOK[[]repositoryInfo](t, env.sess, "list_repositories", map[string]any{
			"path": filepath.Join(env.repoA.Path, "sub", "dir"),
		})
		if len(subdir) != 1 || subdir[0].ID != env.repoA.ID {
			t.Fatalf("subdirectory path lookup = %+v, want only redpen", subdir)
		}

		// "/tmp/.../red" is a prefix of "/tmp/.../redpen" but must not match.
		sibling := callToolOK[[]repositoryInfo](t, env.sess, "list_repositories", map[string]any{
			"path": filepath.Join(env.root, "red"),
		})
		if len(sibling) != 0 {
			t.Fatalf("non-matching sibling lookup = %+v, want empty", sibling)
		}

		missing := callToolOK[[]repositoryInfo](t, env.sess, "list_repositories", map[string]any{
			"path": filepath.Join(env.root, "does-not-exist"),
		})
		if len(missing) != 0 {
			t.Fatalf("missing path lookup = %+v, want empty", missing)
		}
	})

	t.Run("list_unresolved_comments", func(t *testing.T) {
		env := setupEnv(t, transport)

		allUnresolved := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{})
		if len(allUnresolved) != 2 {
			t.Fatalf("all unresolved = %d threads, want 2: %+v", len(allUnresolved), allUnresolved)
		}
		ids := make(map[string]bool)
		for _, th := range allUnresolved {
			ids[th.ThreadID] = true
			if th.Status != "unresolved" {
				t.Errorf("thread %s status = %q, want unresolved", th.ThreadID, th.Status)
			}
		}
		if !ids[env.threadA.ID] || !ids[env.threadB.ID] || ids[env.threadResolved.ID] {
			t.Fatalf("all unresolved thread ids = %v", ids)
		}

		assertOnlyThreadA := func(t *testing.T, threads []threadInfo) {
			t.Helper()
			if len(threads) != 1 {
				t.Fatalf("want exactly 1 thread, got %d: %+v", len(threads), threads)
			}
			th := threads[0]
			if th.ThreadID != env.threadA.ID ||
				th.RepoID != env.repoA.ID ||
				th.RepoName != "redpen" ||
				th.RepoPath != env.repoA.Path ||
				th.ChangeID != "vlvsquroabcdef" ||
				th.CommitID != "113f234dabcd" ||
				th.FilePath != "internal/jj/client.go" ||
				th.Side != "new" ||
				th.StartLine == nil || *th.StartLine != 42 ||
				th.EndLine == nil || *th.EndLine != 45 ||
				th.LineSnippet != "cmd := exec.CommandContext(ctx, ...)" ||
				th.Status != "unresolved" ||
				th.CreatedAt == "" || th.UpdatedAt == "" {
				t.Fatalf("thread A JSON mismatch: %+v", th)
			}
			if len(th.Comments) != 1 {
				t.Fatalf("thread A comments = %d, want 1", len(th.Comments))
			}
			c := th.Comments[0]
			if c.ID == "" || c.AuthorType != "user" || c.AuthorName != "user" ||
				c.Body != env.threadA.Comments[0].Body || c.CreatedAt == "" {
				t.Fatalf("thread A comment JSON mismatch: %+v", c)
			}
		}

		byPath := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo": env.repoA.Path,
		})
		assertOnlyThreadA(t, byPath)

		byName := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo": "redpen",
		})
		assertOnlyThreadA(t, byName)

		byID := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo": env.repoA.ID,
		})
		assertOnlyThreadA(t, byID)

		bySubdir := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo": filepath.Join(env.repoA.Path, "sub", "dir"),
		})
		assertOnlyThreadA(t, bySubdir)

		byChangePrefix := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":      "redpen",
			"change_id": "vlvsq",
		})
		assertOnlyThreadA(t, byChangePrefix)

		noChangeMatch := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":      "redpen",
			"change_id": "zzzzz",
		})
		if len(noChangeMatch) != 0 {
			t.Fatalf("change prefix non-match = %+v, want empty", noChangeMatch)
		}

		byCommitPrefix := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":      "redpen",
			"commit_id": "113f",
		})
		assertOnlyThreadA(t, byCommitPrefix)

		// Resolved threads are excluded by default, included on request.
		excludedResolved := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":      "redpen",
			"change_id": "resolved",
		})
		if len(excludedResolved) != 0 {
			t.Fatalf("resolved thread unexpectedly returned by default: %+v", excludedResolved)
		}

		withResolved := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":             "redpen",
			"change_id":        "resolved",
			"include_resolved": true,
		})
		if len(withResolved) != 1 || withResolved[0].ThreadID != env.threadResolved.ID ||
			withResolved[0].Status != "resolved" {
			t.Fatalf("include_resolved = %+v, want resolved thread", withResolved)
		}

		allRedpen := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":             "redpen",
			"include_resolved": true,
		})
		if len(allRedpen) != 2 {
			t.Fatalf("redpen include_resolved = %d threads, want 2", len(allRedpen))
		}

		byCommitResolved := callToolOK[[]threadInfo](t, env.sess, "list_unresolved_comments", map[string]any{
			"repo":             "redpen",
			"commit_id":        "deadbe",
			"include_resolved": true,
		})
		if len(byCommitResolved) != 1 || byCommitResolved[0].ThreadID != env.threadResolved.ID {
			t.Fatalf("commit prefix resolved lookup = %+v", byCommitResolved)
		}

		// A sibling prefix must not match the redpen repository either; an
		// unmatched explicit repo is a tool error.
		callToolExpectError(t, env.sess, "list_unresolved_comments",
			map[string]any{"repo": filepath.Join(env.root, "red")}, "not found")

		callToolExpectError(t, env.sess, "list_unresolved_comments",
			map[string]any{"repo": "no-such-repo"}, "not found")
	})

	t.Run("reply_to_comment", func(t *testing.T) {
		env := setupEnv(t, transport)
		eventCh, unsubscribe := env.broker.Subscribe()
		defer unsubscribe()

		// Reply without resolving.
		thread := callToolOK[threadInfo](t, env.sess, "reply_to_comment", map[string]any{
			"thread_id":   env.threadA.ID,
			"body":        "Fixed by adding --ignore-working-copy.",
			"author_name": "opencode",
		})
		if thread.ThreadID != env.threadA.ID || thread.Status != "unresolved" {
			t.Fatalf("reply result = %+v, want unresolved thread A", thread)
		}
		if len(thread.Comments) != 2 {
			t.Fatalf("comments after reply = %d, want 2", len(thread.Comments))
		}
		last := thread.Comments[len(thread.Comments)-1]
		if last.AuthorType != "agent" || last.AuthorName != "opencode" ||
			last.Body != "Fixed by adding --ignore-working-copy." {
			t.Fatalf("reply comment = %+v", last)
		}
		evt := expectEvent(t, eventCh, "comment_added", env.threadA.ID)
		if evt.RepoID != env.repoA.ID || evt.ChangeID != "vlvsquroabcdef" {
			t.Fatalf("comment_added event = %+v", evt)
		}
		expectNoEvent(t, eventCh)

		// Default author name is "agent".
		thread = callToolOK[threadInfo](t, env.sess, "reply_to_comment", map[string]any{
			"thread_id": env.threadA.ID,
			"body":      "Default author reply.",
		})
		last = thread.Comments[len(thread.Comments)-1]
		if last.AuthorName != "agent" || last.AuthorType != "agent" {
			t.Fatalf("default agent reply comment = %+v", last)
		}
		expectEvent(t, eventCh, "comment_added", env.threadA.ID)
		expectNoEvent(t, eventCh)

		// Reply and resolve in the same call.
		thread = callToolOK[threadInfo](t, env.sess, "reply_to_comment", map[string]any{
			"thread_id":   env.threadA.ID,
			"body":        "All done.",
			"author_name": "antigravity",
			"resolve":     true,
		})
		if thread.Status != "resolved" {
			t.Fatalf("reply+resolve status = %q, want resolved", thread.Status)
		}
		last = thread.Comments[len(thread.Comments)-1]
		if last.AuthorName != "antigravity" || last.AuthorType != "agent" || last.Body != "All done." {
			t.Fatalf("final reply comment = %+v", last)
		}
		expectEvent(t, eventCh, "comment_added", env.threadA.ID)
		expectEvent(t, eventCh, "thread_updated", env.threadA.ID)
		expectNoEvent(t, eventCh)

		stored, err := env.store.GetThread(context.Background(), env.threadA.ID)
		if err != nil {
			t.Fatalf("GetThread: %v", err)
		}
		if stored.Status != "resolved" || stored.ResolvedBy != "antigravity" || stored.ResolvedAt == nil {
			t.Fatalf("stored thread after reply+resolve = %+v", stored.Thread)
		}
		if len(stored.Comments) != 4 {
			t.Fatalf("stored comments = %d, want 4", len(stored.Comments))
		}

		callToolExpectError(t, env.sess, "reply_to_comment", map[string]any{
			"thread_id": "missing-thread-id",
			"body":      "hello",
		}, "not found")
	})

	t.Run("resolve_comment", func(t *testing.T) {
		env := setupEnv(t, transport)
		eventCh, unsubscribe := env.broker.Subscribe()
		defer unsubscribe()

		// Resolve with an optional closing reply.
		thread := callToolOK[threadInfo](t, env.sess, "resolve_comment", map[string]any{
			"thread_id":   env.threadA.ID,
			"resolved_by": "opencode",
			"reply_body":  "Closing this out.",
		})
		if thread.Status != "resolved" || thread.ThreadID != env.threadA.ID {
			t.Fatalf("resolve result = %+v, want resolved thread A", thread)
		}
		if len(thread.Comments) != 2 {
			t.Fatalf("comments after resolve = %d, want 2", len(thread.Comments))
		}
		last := thread.Comments[len(thread.Comments)-1]
		if last.AuthorType != "agent" || last.AuthorName != "opencode" || last.Body != "Closing this out." {
			t.Fatalf("closing reply = %+v", last)
		}
		evt := expectEvent(t, eventCh, "comment_added", env.threadA.ID)
		if evt.RepoID != env.repoA.ID || evt.ChangeID != "vlvsquroabcdef" {
			t.Fatalf("comment_added event = %+v", evt)
		}
		expectEvent(t, eventCh, "thread_updated", env.threadA.ID)
		expectNoEvent(t, eventCh)

		stored, err := env.store.GetThread(context.Background(), env.threadA.ID)
		if err != nil {
			t.Fatalf("GetThread: %v", err)
		}
		if stored.Status != "resolved" || stored.ResolvedBy != "opencode" || stored.ResolvedAt == nil {
			t.Fatalf("stored resolved thread = %+v", stored.Thread)
		}
		if len(stored.Comments) != 2 {
			t.Fatalf("stored comments = %d, want 2", len(stored.Comments))
		}

		// Reopen with resolved: false; resolved_by is ignored and no reply is added.
		reopened := callToolOK[threadInfo](t, env.sess, "resolve_comment", map[string]any{
			"thread_id":   env.threadA.ID,
			"resolved":    false,
			"resolved_by": "ignored-on-reopen",
		})
		if reopened.Status != "unresolved" {
			t.Fatalf("reopened status = %q, want unresolved", reopened.Status)
		}
		if len(reopened.Comments) != 2 {
			t.Fatalf("comments after reopen = %d, want 2", len(reopened.Comments))
		}
		expectEvent(t, eventCh, "thread_updated", env.threadA.ID)
		expectNoEvent(t, eventCh)

		stored, err = env.store.GetThread(context.Background(), env.threadA.ID)
		if err != nil {
			t.Fatalf("GetThread after reopen: %v", err)
		}
		if stored.Status != "unresolved" || stored.ResolvedBy != "" || stored.ResolvedAt != nil {
			t.Fatalf("stored reopened thread = %+v", stored.Thread)
		}

		// Resolve explicitly with the default resolved_by ("agent") and no reply.
		resolvedAgain := callToolOK[threadInfo](t, env.sess, "resolve_comment", map[string]any{
			"thread_id": env.threadA.ID,
			"resolved":  true,
		})
		if resolvedAgain.Status != "resolved" {
			t.Fatalf("resolvedAgain status = %q, want resolved", resolvedAgain.Status)
		}
		if len(resolvedAgain.Comments) != 2 {
			t.Fatalf("comments after resolve again = %d, want 2", len(resolvedAgain.Comments))
		}
		expectEvent(t, eventCh, "thread_updated", env.threadA.ID)
		expectNoEvent(t, eventCh)

		stored, err = env.store.GetThread(context.Background(), env.threadA.ID)
		if err != nil {
			t.Fatalf("GetThread after resolve again: %v", err)
		}
		if stored.Status != "resolved" || stored.ResolvedBy != "agent" || stored.ResolvedAt == nil {
			t.Fatalf("stored re-resolved thread = %+v", stored.Thread)
		}

		// Resolve a thread in another repo to verify events carry that repo's metadata.
		threadB := callToolOK[threadInfo](t, env.sess, "resolve_comment", map[string]any{
			"thread_id": env.threadB.ID,
		})
		if threadB.Status != "resolved" || threadB.RepoID != env.repoB.ID {
			t.Fatalf("thread B resolve result = %+v", threadB)
		}
		evt = expectEvent(t, eventCh, "thread_updated", env.threadB.ID)
		if evt.RepoID != env.repoB.ID || evt.ChangeID != "otherchange9999" {
			t.Fatalf("thread B event = %+v", evt)
		}
		expectNoEvent(t, eventCh)

		callToolExpectError(t, env.sess, "resolve_comment", map[string]any{
			"thread_id": "missing-thread-id",
		}, "not found")
	})
}

func TestNilBroker(t *testing.T) {
	// `redpen mcp` runs with a nil broker (no browser SSE subscribers).
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "redpen.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	repoDir := filepath.Join(root, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	repo, err := store.CreateRepo(context.Background(), "repo", repoDir, "")
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	thread, err := store.CreateThread(context.Background(), db.CreateThreadInput{
		RepoID:     repo.ID,
		ChangeID:   "change1",
		CommitID:   "commit1",
		FilePath:   "main.go",
		Side:       "new",
		Body:       "comment",
		AuthorType: "user",
		AuthorName: "user",
	})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}

	srv := New(store, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.mcp.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	replied := callToolOK[threadInfo](t, sess, "reply_to_comment", map[string]any{
		"thread_id":   thread.ID,
		"body":        "agent reply without broker",
		"author_name": "agent",
		"resolve":     true,
	})
	if replied.Status != "resolved" || len(replied.Comments) != 2 {
		t.Fatalf("reply+resolve with nil broker = %+v", replied)
	}
}

func TestWorkspacePathResolutionAndSharedComments(t *testing.T) {
	root := t.TempDir()
	mainDir := filepath.Join(root, "main")
	sideDir := filepath.Join(root, "side")
	if err := os.MkdirAll(filepath.Join(mainDir, ".jj", "repo"), 0o755); err != nil {
		t.Fatalf("mkdir main repo: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sideDir, ".jj"), 0o755); err != nil {
		t.Fatalf("mkdir side workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sideDir, ".jj", "repo"), []byte("../../main/.jj/repo\n"), 0o644); err != nil {
		t.Fatalf("write side repo pointer: %v", err)
	}

	store, err := db.Open(filepath.Join(root, "redpen.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()
	repo, err := store.CreateRepoWithIdentity(ctx, "main", mainDir, "", db.RepoIdentity{
		SharedRepoPath: filepath.Join(mainDir, ".jj", "repo"),
		WorkspaceName:  "default",
	})
	if err != nil {
		t.Fatalf("create main repo: %v", err)
	}
	thread, err := store.CreateThread(ctx, db.CreateThreadInput{
		RepoID:     repo.ID,
		ChangeID:   "workspacechange1",
		CommitID:   "workspacecommit1",
		FilePath:   "main.go",
		Side:       "new",
		Body:       "shared workspace comment",
		AuthorType: "user",
		AuthorName: "user",
	})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}

	srv := New(store, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.mcp.Run(serverCtx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	// A path inside the unregistered linked workspace resolves to the
	// registered main workspace sharing the same jj repository.
	unregisteredPath := filepath.Join(sideDir, "pkg", "main.go")
	repos := callToolOK[[]repositoryInfo](t, sess, "list_repositories", map[string]any{
		"path": unregisteredPath,
	})
	if len(repos) != 1 || repos[0].ID != repo.ID {
		t.Fatalf("list_repositories(workspace path) = %+v, want main repo %s", repos, repo.ID)
	}

	threads := callToolOK[[]threadInfo](t, sess, "list_unresolved_comments", map[string]any{
		"repo": unregisteredPath,
	})
	if len(threads) != 1 || threads[0].ThreadID != thread.ID {
		t.Fatalf("list_unresolved_comments(workspace path) = %+v, want thread %s", threads, thread.ID)
	}
}
