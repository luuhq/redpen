// Package jj wraps the Jujutsu (`jj`) CLI for browsing and basic write
// operations.
package jj

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"redpen/internal/repoinfo"
)

const (
	defaultTimeout = 15 * time.Second
	networkTimeout = 60 * time.Second
	writeTimeout   = 30 * time.Second
	defaultLimit   = 50
	maxLimit       = 500
	defaultRevset  = "ancestors(@, 50) | heads(all())"
)

// logTemplate emits one JSON object per commit using JJ's json() helper.
// stringify() is used for the short IDs because JSON-encoding a
// ShortestIdPrefix directly would produce an object ({prefix, rest}) rather
// than a plain string on jj 0.48.
const logTemplate = `"{" ++
  "\"change_id\":" ++ json(change_id) ++ "," ++
  "\"change_id_short\":" ++ json(stringify(change_id.shortest(8))) ++ "," ++
  "\"commit_id\":" ++ json(commit_id) ++ "," ++
  "\"commit_id_short\":" ++ json(stringify(commit_id.shortest(8))) ++ "," ++
  "\"parents\":[" ++ parents.map(|p| json(p.commit_id())).join(",") ++ "]," ++
  "\"description\":" ++ json(description) ++ "," ++
  "\"author_name\":" ++ json(author.name()) ++ "," ++
  "\"author_email\":" ++ json(author.email()) ++ "," ++
  "\"author_timestamp\":" ++ json(author.timestamp()) ++ "," ++
  "\"committer_timestamp\":" ++ json(committer.timestamp()) ++ "," ++
  "\"bookmarks\":[" ++ local_bookmarks.map(|b| json(b.name())).join(",") ++ "]," ++
  "\"remote_bookmarks\":[" ++ remote_bookmarks.filter(|b| b.remote() != "git").map(|b| json(stringify(b.name() ++ "@" ++ b.remote()))).join(",") ++ "]," ++
  "\"tags\":[" ++ tags.map(|t| json(t.name())).join(",") ++ "]," ++
  "\"empty\":" ++ if(empty, "true", "false") ++ "," ++
  "\"conflict\":" ++ if(conflict, "true", "false") ++ "," ++
  "\"immutable\":" ++ if(immutable, "true", "false") ++ "," ++
  "\"current_working_copy\":" ++ if(current_working_copy, "true", "false") ++ "," ++
  "\"working_copies\":" ++ json(self.working_copies().map(|w| w.name())) ++
"}\n"`

// Client executes the jj CLI against repositories. Read commands run with
// --no-pager --color=never --ignore-working-copy so browsing never snapshots
// or locks the working copy. Write commands omit --ignore-working-copy and are
// serialized per repository.
type Client struct {
	jjBin   string
	timeout time.Duration

	writeLocksMu sync.Mutex
	writeLocks   map[string]*sync.Mutex
}

// NewClient constructs a Client. If jjBin is empty it defaults to "jj".
func NewClient(jjBin string) *Client {
	jjBin = strings.TrimSpace(jjBin)
	if jjBin == "" {
		jjBin = "jj"
	}
	return &Client{
		jjBin:      jjBin,
		timeout:    defaultTimeout,
		writeLocks: make(map[string]*sync.Mutex),
	}
}

// run invokes jj directly (never through a shell) with the mandatory global
// flags and returns stdout.
func (c *Client) run(ctx context.Context, repoPath string, args ...string) ([]byte, error) {
	timeout := c.timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Run from the repository root so jj reports repository-relative paths in
	// output such as `diff --summary`, and so filesets passed after `--` are
	// interpreted relative to the repository rather than the server's cwd.
	repoDir := repoPath
	if abs, err := filepath.Abs(repoPath); err == nil {
		repoDir = abs
	}

	fullArgs := make([]string, 0, 6+len(args))
	fullArgs = append(fullArgs,
		"--no-pager",
		"--color=never",
		"--ignore-working-copy",
		"-R", repoDir,
	)
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, c.jjBin, fullArgs...)
	cmd.Dir = repoDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("jj %s timed out after %s", strings.Join(args, " "), timeout)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("jj %s failed: %s", strings.Join(args, " "), detail)
	}
	return stdout.Bytes(), nil
}

// WorkspaceInfo describes a registered jj workspace and its shared repository.
type WorkspaceInfo struct {
	WorkspaceRoot  string
	SharedRepoPath string
	WorkspaceName  string
}

// InspectWorkspace verifies that path is a jj workspace (it contains a .jj
// directory) and returns its canonical workspace root, the canonical shared
// repository storage path, and the jj workspace name when available.
func (c *Client) InspectWorkspace(ctx context.Context, path string) (WorkspaceInfo, error) {
	if strings.TrimSpace(path) == "" {
		return WorkspaceInfo{}, fmt.Errorf("repository path must not be empty")
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return WorkspaceInfo{}, fmt.Errorf("resolve repository path %q: %w", path, err)
	}
	resolved := abs
	if sym, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = sym
	}

	info, err := os.Stat(filepath.Join(resolved, ".jj"))
	if err != nil {
		if os.IsNotExist(err) {
			return WorkspaceInfo{}, fmt.Errorf("%q is not a jj repository (missing .jj)", path)
		}
		return WorkspaceInfo{}, fmt.Errorf("inspect %q: %w", path, err)
	}
	if !info.IsDir() {
		return WorkspaceInfo{}, fmt.Errorf("%q is not a jj repository (.jj is not a directory)", path)
	}

	out, err := c.run(ctx, resolved, "root")
	if err != nil {
		return WorkspaceInfo{}, err
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return WorkspaceInfo{}, fmt.Errorf("jj root returned an empty path for %q", path)
	}
	root = filepath.Clean(root)
	if sym, err := filepath.EvalSymlinks(root); err == nil {
		root = sym
	}

	sharedPath, err := repoinfo.SharedRepoPath(root)
	if err != nil {
		return WorkspaceInfo{}, err
	}

	return WorkspaceInfo{
		WorkspaceRoot:  root,
		SharedRepoPath: sharedPath,
		WorkspaceName:  c.workspaceName(ctx, root),
	}, nil
}

// ValidateRepo verifies that path is a jj repository (it contains a .jj
// directory) and returns its canonical, symlink-resolved workspace root path.
func (c *Client) ValidateRepo(ctx context.Context, path string) (string, error) {
	info, err := c.InspectWorkspace(ctx, path)
	if err != nil {
		return "", err
	}
	return info.WorkspaceRoot, nil
}

func (c *Client) workspaceName(ctx context.Context, workspaceRoot string) string {
	out, err := c.run(ctx, workspaceRoot,
		"workspace", "list",
		"-T", `self.name() ++ "\t" ++ if(self.root(), self.root(), "") ++ "\n"`,
	)
	if err != nil {
		return ""
	}
	canonicalRoot := workspaceRoot
	if sym, symErr := filepath.EvalSymlinks(canonicalRoot); symErr == nil {
		canonicalRoot = sym
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, rootPath, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		rootPath = strings.TrimSpace(rootPath)
		if name == "" || rootPath == "" {
			continue
		}
		if !filepath.IsAbs(rootPath) {
			rootPath = filepath.Join(workspaceRoot, rootPath)
		}
		rootPath = filepath.Clean(rootPath)
		if sym, symErr := filepath.EvalSymlinks(rootPath); symErr == nil {
			rootPath = sym
		}
		if rootPath == canonicalRoot {
			return name
		}
	}
	return ""
}

// Log returns commits matching revset. An empty revset uses the default
// recent-history revset. Limits outside [1, 500] are defaulted to 50 or
// clamped to 500 respectively.
func (c *Client) Log(ctx context.Context, repoPath, revset string, limit int) ([]Commit, error) {
	if strings.TrimSpace(revset) == "" {
		revset = defaultRevset
	}
	limit = normalizeLimit(limit)
	return c.log(ctx, repoPath, revset, limit)
}

func (c *Client) log(ctx context.Context, repoPath, revset string, limit int) ([]Commit, error) {
	out, err := c.run(ctx, repoPath,
		"log",
		"--no-graph",
		"-r", revset,
		"-n", strconv.Itoa(limit),
		"-T", logTemplate,
	)
	if err != nil {
		return nil, err
	}

	commits := make([]Commit, 0)
	for _, rawLine := range bytes.Split(out, []byte("\n")) {
		line := strings.TrimSpace(string(rawLine))
		if line == "" {
			continue
		}
		var commit Commit
		if err := json.Unmarshal([]byte(line), &commit); err != nil {
			return nil, fmt.Errorf("parse jj log output: %w", err)
		}
		if commit.Parents == nil {
			commit.Parents = []string{}
		}
		if commit.Bookmarks == nil {
			commit.Bookmarks = []string{}
		}
		if commit.RemoteBookmarks == nil {
			commit.RemoteBookmarks = []string{}
		}
		if commit.Tags == nil {
			commit.Tags = []string{}
		}
		if commit.WorkingCopies == nil {
			commit.WorkingCopies = []string{}
		}
		commits = append(commits, commit)
	}
	return commits, nil
}

// CommitInfo returns metadata for commitID together with the file summary of
// the commit's diff against its parent(s).
func (c *Client) CommitInfo(ctx context.Context, repoPath, commitID string) (Commit, []FileSummary, error) {
	if strings.TrimSpace(commitID) == "" {
		return Commit{}, nil, fmt.Errorf("commit id must not be empty")
	}

	commits, err := c.log(ctx, repoPath, commitID, 1)
	if err != nil {
		return Commit{}, nil, err
	}
	if len(commits) == 0 {
		return Commit{}, nil, fmt.Errorf("commit %q not found", commitID)
	}

	out, err := c.run(ctx, repoPath, "diff", "-r", commitID, "--summary")
	if err != nil {
		return Commit{}, nil, err
	}

	files := make([]FileSummary, 0)
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if file, ok := parseSummaryLine(line); ok {
			files = append(files, file)
		}
	}
	return commits[0], files, nil
}

// Diff returns the parsed unified git diff for commitID, optionally limited to
// a single file path. contextLines sets the amount of context around changes.
func (c *Client) Diff(ctx context.Context, repoPath, commitID, filePath string, contextLines int) ([]DiffFile, error) {
	if strings.TrimSpace(commitID) == "" {
		return nil, fmt.Errorf("commit id must not be empty")
	}
	if contextLines < 0 {
		contextLines = 3
	}

	args := []string{
		"diff",
		"-r", commitID,
		"--git",
		fmt.Sprintf("--context=%d", contextLines),
	}
	if filePath != "" {
		args = append(args, "--", filePath)
	}

	out, err := c.run(ctx, repoPath, args...)
	if err != nil {
		return nil, err
	}
	return ParseUnifiedDiff(string(out)), nil
}

// repoLock returns the mutex guarding write operations for repoPath. The key
// is the shared repository storage path when repoPath is a jj workspace, so
// writes from different workspaces of the same repository serialize together.
func (c *Client) repoLock(repoPath string) *sync.Mutex {
	key := repoPath
	if abs, err := filepath.Abs(repoPath); err == nil {
		key = abs
	}
	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}
	key = filepath.Clean(key)
	if shared, err := repoinfo.SharedRepoPath(key); err == nil && shared != "" {
		key = shared
	}

	c.writeLocksMu.Lock()
	defer c.writeLocksMu.Unlock()
	if c.writeLocks == nil {
		c.writeLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := c.writeLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		c.writeLocks[key] = mu
	}
	return mu
}

// runWrite invokes a mutating jj command directly (never through a shell).
// Unlike run, it omits --ignore-working-copy because these commands mutate
// repository state. It returns combined, trimmed stdout and stderr output even
// when the command succeeds, since jj prints useful status messages to stderr.
func (c *Client) runWrite(ctx context.Context, repoPath string, timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = writeTimeout
	}

	lock := c.repoLock(repoPath)
	lock.Lock()
	defer lock.Unlock()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	repoDir := repoPath
	if abs, err := filepath.Abs(repoPath); err == nil {
		repoDir = abs
	}

	fullArgs := make([]string, 0, 4+len(args))
	fullArgs = append(fullArgs,
		"--no-pager",
		"--color=never",
		"-R", repoDir,
	)
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, c.jjBin, fullArgs...)
	cmd.Dir = repoDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	output := combineOutput(stdout.String(), stderr.String())
	if runErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return output, fmt.Errorf("jj %s timed out after %s", strings.Join(args, " "), timeout)
		}
		detail := output
		if detail == "" {
			detail = runErr.Error()
		}
		return output, fmt.Errorf("jj %s failed: %s", strings.Join(args, " "), detail)
	}
	return output, nil
}

func combineOutput(stdout, stderr string) string {
	parts := make([]string, 0, 2)
	if s := strings.TrimSpace(stdout); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(stderr); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}

func validateBookmarkName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("bookmark name must not be empty")
	}
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return fmt.Errorf("bookmark name must not contain whitespace")
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("bookmark name must not start with '-'")
	}
	return nil
}

func validateRevisionArg(label, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s must not be empty", label)
	}
	if strings.HasPrefix(strings.TrimSpace(value), "-") {
		return fmt.Errorf("%s must not start with '-'", label)
	}
	return nil
}

func validateOptionalArg(label, value string) error {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(strings.TrimSpace(value), "-") {
		return fmt.Errorf("%s must not start with '-'", label)
	}
	return nil
}

// SetBookmark creates or moves bookmark name to revision. Moving a bookmark
// backwards requires allowBackwards.
func (c *Client) SetBookmark(ctx context.Context, repoPath, name, revision string, allowBackwards bool) (string, error) {
	if err := validateBookmarkName(name); err != nil {
		return "", err
	}
	if err := validateRevisionArg("revision", revision); err != nil {
		return "", err
	}

	args := []string{"bookmark", "set", name, "-r", revision}
	if allowBackwards {
		args = append(args, "--allow-backwards")
	}
	return c.runWrite(ctx, repoPath, writeTimeout, args...)
}

// DeleteBookmark deletes the named bookmark.
func (c *Client) DeleteBookmark(ctx context.Context, repoPath, name string) (string, error) {
	if err := validateBookmarkName(name); err != nil {
		return "", err
	}
	return c.runWrite(ctx, repoPath, writeTimeout, "bookmark", "delete", name)
}

// Squash moves changes from revision into another revision (the parent by
// default, or into when provided). When message is empty the destination
// description is reused so jj never opens an interactive editor.
func (c *Client) Squash(ctx context.Context, repoPath, revision, into, message string) (string, error) {
	if err := validateRevisionArg("revision", revision); err != nil {
		return "", err
	}
	if into != "" {
		if err := validateOptionalArg("into", into); err != nil {
			return "", err
		}
	}

	args := []string{"squash", "-r", revision}
	if into != "" {
		args = append(args, "--into", into)
	}
	if message != "" {
		args = append(args, "-m", message)
	} else {
		args = append(args, "--use-destination-message")
	}
	return c.runWrite(ctx, repoPath, writeTimeout, args...)
}

// Describe sets the full commit description for revision without opening an
// interactive editor.
func (c *Client) Describe(ctx context.Context, repoPath, revision, description string) (string, error) {
	if err := validateRevisionArg("revision", revision); err != nil {
		return "", err
	}
	return c.runWrite(ctx, repoPath, writeTimeout, "describe", "-r", revision, "-m", description)
}

// SetCommitTitle updates the first line of a commit's description while
// preserving the remaining body text. The title must be a single non-empty line.
func (c *Client) SetCommitTitle(ctx context.Context, repoPath, revision, title string) (string, error) {
	if err := validateRevisionArg("revision", revision); err != nil {
		return "", err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return "", fmt.Errorf("commit title must not be empty")
	}
	if strings.ContainsAny(title, "\r\n") {
		return "", fmt.Errorf("commit title must be a single line")
	}

	commits, err := c.log(ctx, repoPath, revision, 1)
	if err != nil {
		return "", err
	}
	if len(commits) == 0 {
		return "", fmt.Errorf("commit %q not found", revision)
	}
	return c.Describe(ctx, repoPath, revision, replaceDescriptionTitle(commits[0].Description, title))
}

func replaceDescriptionTitle(description, title string) string {
	lineEnd := strings.IndexByte(description, '\n')
	if lineEnd < 0 {
		return title
	}
	return title + "\n" + description[lineEnd+1:]
}

// GitFetch fetches from the given remote (or jj's default remotes when empty).
func (c *Client) GitFetch(ctx context.Context, repoPath, remote string) (string, error) {
	if err := validateOptionalArg("remote", remote); err != nil {
		return "", err
	}
	args := []string{"git", "fetch"}
	if remote != "" {
		args = append(args, "--remote", remote)
	}
	return c.runWrite(ctx, repoPath, networkTimeout, args...)
}

// GitPull fetches from the remote and rebases the current branch onto trunk().
func (c *Client) GitPull(ctx context.Context, repoPath, remote string) (string, error) {
	fetchOut, err := c.GitFetch(ctx, repoPath, remote)
	if err != nil {
		return fetchOut, err
	}

	rebaseOut, rebaseErr := c.runWrite(ctx, repoPath, networkTimeout, "rebase", "-b", "@", "-d", "trunk()")
	combined := combineOutput(fetchOut, rebaseOut)
	if rebaseErr != nil {
		if isMissingTrunkError(rebaseErr) {
			note := "No trunk() revision is available yet; skipped rebase onto trunk()."
			return combineOutput(fetchOut, note), nil
		}
		return combined, fmt.Errorf("rebase onto trunk(): %w", rebaseErr)
	}
	return combined, nil
}

func isMissingTrunkError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "trunk()") &&
		(strings.Contains(msg, "doesn't exist") ||
			strings.Contains(msg, "does not exist") ||
			strings.Contains(msg, "no such") ||
			strings.Contains(msg, "not found")) ||
		(strings.Contains(msg, "trunk") && strings.Contains(msg, "doesn't exist"))
}

// GitPush pushes a named bookmark to the remote. On jj 0.48, --bookmark
// automatically tracks new remote bookmarks and --allow-new does not exist, so
// allowNew is accepted for API compatibility without passing an unsupported
// flag. Pushing by change ID is intentionally rejected because jj's --change
// creates persistent generated push-<change> bookmarks.
func (c *Client) GitPush(ctx context.Context, repoPath, bookmark, changeID, remote string, allowNew bool) (string, error) {
	if err := validateOptionalArg("remote", remote); err != nil {
		return "", err
	}
	if changeID != "" {
		if err := validateRevisionArg("change_id", changeID); err != nil {
			return "", err
		}
	}
	if strings.TrimSpace(bookmark) == "" {
		return "", fmt.Errorf("bookmark is required to push a commit; set a bookmark first")
	}
	if err := validateBookmarkName(bookmark); err != nil {
		return "", err
	}

	args := []string{"git", "push"}
	if remote != "" {
		args = append(args, "--remote", remote)
	}
	args = append(args, "--bookmark", bookmark)
	// jj 0.48 has no --allow-new flag; --bookmark auto-tracks new bookmarks.
	// Keep allowNew for callers/API compatibility.
	_ = allowNew
	return c.runWrite(ctx, repoPath, networkTimeout, args...)
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}

func parseSummaryLine(line string) (FileSummary, bool) {
	if len(line) < 2 {
		return FileSummary{}, false
	}
	rest := strings.TrimSpace(line[1:])
	if rest == "" {
		return FileSummary{}, false
	}

	switch line[0] {
	case 'M':
		return FileSummary{Path: rest, Status: "modified"}, true
	case 'A':
		return FileSummary{Path: rest, Status: "added"}, true
	case 'D':
		return FileSummary{Path: rest, Status: "deleted"}, true
	case 'R', 'C':
		oldPath, newPath, ok := expandRenameSummary(rest)
		if !ok {
			return FileSummary{}, false
		}
		status := "renamed"
		if line[0] == 'C' {
			status = "copied"
		}
		return FileSummary{Path: newPath, OldPath: oldPath, Status: status}, true
	default:
		return FileSummary{}, false
	}
}

// expandRenameSummary expands jj's compact rename notation such as
// "dir/{old.txt => new.txt}" into the full old and new paths.
func expandRenameSummary(s string) (oldPath, newPath string, ok bool) {
	open := strings.Index(s, "{")
	close := strings.LastIndex(s, "}")
	if open >= 0 && close > open {
		prefix := s[:open]
		suffix := s[close+1:]
		inner := s[open+1 : close]
		idx := strings.Index(inner, " => ")
		if idx < 0 {
			return "", "", false
		}
		oldPart := inner[:idx]
		newPart := inner[idx+len(" => "):]
		return prefix + oldPart + suffix, prefix + newPart + suffix, true
	}

	idx := strings.Index(s, " => ")
	if idx < 0 {
		return "", "", false
	}
	return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+len(" => "):]), true
}
