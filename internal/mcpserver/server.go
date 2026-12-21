// Package mcpserver exposes Redpen's repositories and review comments to AI
// coding agents through the Model Context Protocol. The same set of tools is
// available over Streamable HTTP (mounted at /mcp by `redpen serve`) and over
// stdio (`redpen mcp`).
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"redpen/internal/db"
	"redpen/internal/events"
)

// ServerVersion is advertised to MCP clients during initialization.
const ServerVersion = "0.1.0"

// Server wraps an MCP server bound to a Redpen data store. It is safe to use
// concurrently: the underlying MCP server supports multiple sessions, and all
// state lives in SQLite.
type Server struct {
	store  *db.Store
	broker *events.Broker
	mcp    *mcp.Server
}

// New constructs an MCP server exposing Redpen's four review tools. broker may
// be nil (for example in `redpen mcp` stdio mode), in which case mutations are
// persisted without publishing Server-Sent Events.
func New(store *db.Store, broker *events.Broker) *Server {
	s := &Server{store: store, broker: broker}

	s.mcp = mcp.NewServer(&mcp.Implementation{
		Name:    "redpen",
		Title:   "Redpen code review",
		Version: ServerVersion,
	}, nil)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name: "list_repositories",
		Description: "List registered Jujutsu workspaces/repositories. Optionally pass a filesystem path " +
			"(including a subdirectory or another workspace of a registered jj repository) to resolve the matching repository.",
	}, s.listRepositories)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name: "list_unresolved_comments",
		Description: "List code review comment threads with their repository, jj change/commit IDs, " +
			"file location, code snippet, and conversation history. Unresolved threads are returned by default.",
	}, s.listUnresolvedComments)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name: "reply_to_comment",
		Description: "Post an agent reply to an existing review comment thread, optionally resolving it " +
			"in the same call.",
	}, s.replyToComment)

	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        "resolve_comment",
		Description: "Resolve or reopen a review comment thread, optionally posting a closing agent reply first.",
	}, s.resolveComment)

	return s
}

// HTTPHandler returns the Streamable HTTP MCP handler. Mount it at /mcp on the
// main Redpen HTTP server.
func (s *Server) HTTPHandler() http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return s.mcp
	}, nil)
}

// RunStdio runs the MCP server over stdin/stdout until the client disconnects
// or ctx is cancelled.
func (s *Server) RunStdio(ctx context.Context) error {
	return s.mcp.Run(ctx, &mcp.StdioTransport{})
}

// repositoryInfo is the JSON shape returned by list_repositories.
type repositoryInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	SharedRepoPath  string `json:"shared_repo_path"`
	WorkspaceName   string `json:"workspace_name"`
	UnresolvedCount int    `json:"unresolved_count"`
	Exists          bool   `json:"exists"`
}

type listRepositoriesInput struct {
	Path string `json:"path,omitempty" jsonschema:"optional filesystem path (may be a subdirectory of a registered repository)"`
}

func (s *Server) listRepositories(ctx context.Context, _ *mcp.CallToolRequest, in listRepositoriesInput) (*mcp.CallToolResult, any, error) {
	var (
		repos []*db.Repository
		err   error
	)

	if path := strings.TrimSpace(in.Path); path != "" {
		var repo *db.Repository
		repo, err = s.store.FindRepoByIdentifier(ctx, path)
		switch {
		case err == nil:
			repos = []*db.Repository{repo}
		case errors.Is(err, db.ErrRepoNotFound):
			// A path outside every registered repository matches nothing.
			repos = []*db.Repository{}
		default:
			return nil, nil, fmt.Errorf("look up repository for path %q: %w", path, err)
		}
	} else {
		repos, err = s.store.ListRepos(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list repositories: %w", err)
		}
	}

	out := make([]repositoryInfo, 0, len(repos))
	for _, repo := range repos {
		_, statErr := os.Stat(repo.Path)
		out = append(out, repositoryInfo{
			ID:              repo.ID,
			Name:            repo.Name,
			Path:            repo.Path,
			SharedRepoPath:  repo.SharedRepoPath,
			WorkspaceName:   repo.WorkspaceName,
			UnresolvedCount: repo.UnresolvedCount,
			Exists:          statErr == nil,
		})
	}
	return jsonResult(out)
}

type listUnresolvedCommentsInput struct {
	Repo            string `json:"repo,omitempty" jsonschema:"optional repository id, name, or filesystem path (may be a subdirectory)"`
	ChangeID        string `json:"change_id,omitempty" jsonschema:"optional jj change ID prefix"`
	CommitID        string `json:"commit_id,omitempty" jsonschema:"optional jj commit ID prefix"`
	IncludeResolved bool   `json:"include_resolved,omitempty" jsonschema:"include resolved threads (default false)"`
}

// commentInfo is the JSON shape of a single thread comment.
type commentInfo struct {
	ID         string `json:"id"`
	AuthorType string `json:"author_type"`
	AuthorName string `json:"author_name"`
	Body       string `json:"body"`
	CreatedAt  string `json:"created_at"`
}

// threadInfo is the JSON shape returned by the comment tools.
type threadInfo struct {
	ThreadID       string        `json:"thread_id"`
	RepoID         string        `json:"repo_id"`
	RepoName       string        `json:"repo_name"`
	RepoPath       string        `json:"repo_path"`
	SharedRepoPath string        `json:"shared_repo_path"`
	ChangeID       string        `json:"change_id"`
	CommitID       string        `json:"commit_id"`
	FilePath       string        `json:"file_path"`
	Side           string        `json:"side"`
	StartLine      *int          `json:"start_line,omitempty"`
	EndLine        *int          `json:"end_line,omitempty"`
	LineSnippet    string        `json:"line_snippet"`
	Status         string        `json:"status"`
	CreatedAt      string        `json:"created_at"`
	UpdatedAt      string        `json:"updated_at"`
	Comments       []commentInfo `json:"comments"`
}

func (s *Server) listUnresolvedComments(ctx context.Context, _ *mcp.CallToolRequest, in listUnresolvedCommentsInput) (*mcp.CallToolResult, any, error) {
	filter := db.ListThreadsFilter{
		ChangeID: strings.TrimSpace(in.ChangeID),
		CommitID: strings.TrimSpace(in.CommitID),
		Status:   "unresolved",
	}
	if in.IncludeResolved {
		filter.Status = "all"
	}

	if identifier := strings.TrimSpace(in.Repo); identifier != "" {
		repo, err := s.store.FindRepoByIdentifier(ctx, identifier)
		if err != nil {
			if errors.Is(err, db.ErrRepoNotFound) {
				return nil, nil, fmt.Errorf("repository %q not found; call list_repositories to see registered repositories", identifier)
			}
			return nil, nil, fmt.Errorf("look up repository %q: %w", identifier, err)
		}
		filter.RepoID = repo.ID
	}

	threads, err := s.store.ListThreads(ctx, filter)
	if err != nil {
		return nil, nil, fmt.Errorf("list comment threads: %w", err)
	}

	out := make([]threadInfo, 0, len(threads))
	for _, thread := range threads {
		out = append(out, toThreadInfo(thread))
	}
	return jsonResult(out)
}

type replyToCommentInput struct {
	ThreadID   string `json:"thread_id" jsonschema:"target comment thread id (required)"`
	Body       string `json:"body" jsonschema:"markdown reply body (required)"`
	AuthorName string `json:"author_name,omitempty" jsonschema:"agent display name (default \"agent\")"`
	Resolve    bool   `json:"resolve,omitempty" jsonschema:"also mark the thread resolved (default false)"`
}

func (s *Server) replyToComment(ctx context.Context, _ *mcp.CallToolRequest, in replyToCommentInput) (*mcp.CallToolResult, any, error) {
	threadID := strings.TrimSpace(in.ThreadID)
	if threadID == "" {
		return nil, nil, errors.New("thread_id is required")
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, nil, errors.New("body is required")
	}
	authorName := strings.TrimSpace(in.AuthorName)
	if authorName == "" {
		authorName = "agent"
	}

	thread, err := s.store.AddReply(ctx, threadID, "agent", authorName, body)
	if err != nil {
		return nil, nil, fmt.Errorf("reply to comment thread %q: %w", threadID, err)
	}
	s.publish("comment_added", thread)

	if in.Resolve {
		thread, err = s.store.SetThreadStatus(ctx, threadID, "resolved", authorName)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve comment thread %q: %w", threadID, err)
		}
		s.publish("thread_updated", thread)
	}

	return jsonResult(toThreadInfo(thread))
}

type resolveCommentInput struct {
	ThreadID   string `json:"thread_id" jsonschema:"target comment thread id (required)"`
	Resolved   *bool  `json:"resolved,omitempty" jsonschema:"true to resolve (default), false to reopen"`
	ResolvedBy string `json:"resolved_by,omitempty" jsonschema:"agent display name recorded as resolver (default \"agent\")"`
	ReplyBody  string `json:"reply_body,omitempty" jsonschema:"optional closing agent reply posted before updating status"`
}

func (s *Server) resolveComment(ctx context.Context, _ *mcp.CallToolRequest, in resolveCommentInput) (*mcp.CallToolResult, any, error) {
	threadID := strings.TrimSpace(in.ThreadID)
	if threadID == "" {
		return nil, nil, errors.New("thread_id is required")
	}

	resolved := true
	if in.Resolved != nil {
		resolved = *in.Resolved
	}
	resolvedBy := strings.TrimSpace(in.ResolvedBy)
	if resolvedBy == "" {
		resolvedBy = "agent"
	}

	var thread *db.ThreadWithComments
	if body := strings.TrimSpace(in.ReplyBody); body != "" {
		var err error
		thread, err = s.store.AddReply(ctx, threadID, "agent", resolvedBy, body)
		if err != nil {
			return nil, nil, fmt.Errorf("reply to comment thread %q: %w", threadID, err)
		}
		s.publish("comment_added", thread)
	}

	status := "unresolved"
	if resolved {
		status = "resolved"
	}
	updated, err := s.store.SetThreadStatus(ctx, threadID, status, resolvedBy)
	if err != nil {
		return nil, nil, fmt.Errorf("update comment thread %q status: %w", threadID, err)
	}
	s.publish("thread_updated", updated)

	return jsonResult(toThreadInfo(updated))
}

func (s *Server) publish(eventType string, thread *db.ThreadWithComments) {
	if s.broker == nil || thread == nil {
		return
	}
	s.broker.Publish(events.Event{
		Type:           eventType,
		RepoID:         thread.RepoID,
		SharedRepoPath: thread.SharedRepoPath,
		ThreadID:       thread.ID,
		ChangeID:       thread.ChangeID,
	})
}

func toThreadInfo(thread *db.ThreadWithComments) threadInfo {
	info := threadInfo{
		ThreadID:       thread.ID,
		RepoID:         thread.RepoID,
		RepoName:       thread.RepoName,
		RepoPath:       thread.RepoPath,
		SharedRepoPath: thread.SharedRepoPath,
		ChangeID:       thread.ChangeID,
		CommitID:       thread.CommitID,
		FilePath:       thread.FilePath,
		Side:           thread.Side,
		StartLine:      thread.StartLine,
		EndLine:        thread.EndLine,
		LineSnippet:    thread.LineSnippet,
		Status:         thread.Status,
		CreatedAt:      thread.CreatedAt,
		UpdatedAt:      thread.UpdatedAt,
		Comments:       make([]commentInfo, 0, len(thread.Comments)),
	}
	for _, comment := range thread.Comments {
		info.Comments = append(info.Comments, commentInfo{
			ID:         comment.ID,
			AuthorType: comment.AuthorType,
			AuthorName: comment.AuthorName,
			Body:       comment.Body,
			CreatedAt:  comment.CreatedAt,
		})
	}
	return info
}

// jsonResult marshals value into a text content block. The MCP tool output is
// a JSON array (or object) rather than a schema-constrained structured output.
func jsonResult(value any) (*mcp.CallToolResult, any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, nil, fmt.Errorf("encode tool result: %w", err)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}, nil, nil
}
