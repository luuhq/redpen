// Package api implements the Redpen REST API, SSE event stream, and HTTP
// server wiring.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"

	"redpen/internal/db"
	"redpen/internal/events"
	"redpen/internal/jj"
)

const maxRequestBody = 1 << 20 // 1 MiB

// Server holds the dependencies of the HTTP API.
type Server struct {
	store      *db.Store
	jjClient   *jj.Client
	broker     *events.Broker
	mcpHandler http.Handler
	staticFS   fs.FS
}

// NewServer constructs a Server with the required data dependencies.
func NewServer(store *db.Store, jjClient *jj.Client, broker *events.Broker) *Server {
	return &Server{
		store:    store,
		jjClient: jjClient,
		broker:   broker,
	}
}

// SetMCPHandler mounts an optional MCP HTTP handler at /mcp.
func (s *Server) SetMCPHandler(handler http.Handler) {
	s.mcpHandler = handler
}

// SetStaticFS mounts an optional embedded frontend filesystem for SPA serving.
func (s *Server) SetStaticFS(staticFS fs.FS) {
	s.staticFS = staticFS
}

// Handler returns the fully wired HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/repos", s.handleListRepos)
	mux.HandleFunc("POST /api/v1/repos", s.handleCreateRepo)
	mux.HandleFunc("PATCH /api/v1/repos/{repoId}", s.handleUpdateRepo)
	mux.HandleFunc("DELETE /api/v1/repos/{repoId}", s.handleDeleteRepo)

	mux.HandleFunc("GET /api/v1/repos/{repoId}/log", s.handleRepoLog)
	mux.HandleFunc("GET /api/v1/repos/{repoId}/commits/{commitId}", s.handleCommitInfo)
	mux.HandleFunc("GET /api/v1/repos/{repoId}/commits/{commitId}/diff", s.handleCommitDiff)

	mux.HandleFunc("POST /api/v1/repos/{repoId}/bookmarks", s.handleSetBookmark)
	mux.HandleFunc("DELETE /api/v1/repos/{repoId}/bookmarks/{name}", s.handleDeleteBookmark)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/squash", s.handleSquash)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/describe", s.handleDescribeCommit)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/git/fetch", s.handleGitFetch)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/git/pull", s.handleGitPull)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/git/push", s.handleGitPush)

	mux.HandleFunc("GET /api/v1/repos/{repoId}/threads", s.handleListThreads)
	mux.HandleFunc("POST /api/v1/repos/{repoId}/threads", s.handleCreateThread)
	mux.HandleFunc("POST /api/v1/threads/{threadId}/replies", s.handleAddReply)
	mux.HandleFunc("PATCH /api/v1/threads/{threadId}", s.handleUpdateThread)
	mux.HandleFunc("DELETE /api/v1/threads/{threadId}", s.handleDeleteThread)
	mux.HandleFunc("PATCH /api/v1/comments/{commentId}", s.handleUpdateComment)
	mux.HandleFunc("DELETE /api/v1/comments/{commentId}", s.handleDeleteComment)

	mux.HandleFunc("GET /api/v1/events", s.handleEvents)

	if s.mcpHandler != nil {
		mux.Handle("/mcp", s.mcpHandler)
		mux.Handle("/mcp/", s.mcpHandler)
	}

	if s.staticFS != nil {
		mux.HandleFunc("/", s.handleStatic)
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusNotFound, "not found")
				return
			}
			writeError(w, http.StatusNotFound, "not found")
		})
	}

	return withCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if info, err := fs.Stat(s.staticFS, clean); err == nil && !info.IsDir() {
		http.FileServer(http.FS(s.staticFS)).ServeHTTP(w, r)
		return
	}

	data, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// withCORS allows browser-based dev clients running on localhost origins to
// call the API, and answers preflight requests.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && isLocalOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1"
}

type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string {
	return e.message
}

func badRequest(format string, args ...any) error {
	return &httpError{status: http.StatusBadRequest, message: fmt.Sprintf(format, args...)}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode response: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusNoContent {
		_, _ = w.Write(data)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	data, err := json.Marshal(map[string]string{"error": message})
	if err != nil {
		data = []byte(`{"error":"internal server error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func mapError(w http.ResponseWriter, err error) {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, he.status, he.message)
		return
	}
	switch {
	case errors.Is(err, db.ErrRepoNotFound),
		errors.Is(err, db.ErrThreadNotFound),
		errors.Is(err, db.ErrCommentNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrLastCommentInThread):
		writeError(w, http.StatusBadRequest, err.Error())
	case isUniqueConstraintError(err):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBody))
	if err := dec.Decode(dst); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	return nil
}

// decodeOptionalJSON behaves like decodeJSON but accepts an empty request body.
func decodeOptionalJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestBody))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return badRequest("invalid JSON body: %v", err)
	}
	return nil
}
