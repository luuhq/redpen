package api

import (
	"net/http"
	"strconv"
	"strings"

	"redpen/internal/db"
	"redpen/internal/events"
)

func (s *Server) lookupRepo(w http.ResponseWriter, r *http.Request) (*db.Repository, bool) {
	repo, err := s.store.GetRepo(r.Context(), r.PathValue("repoId"))
	if err != nil {
		mapError(w, err)
		return nil, false
	}
	return repo, true
}

func (s *Server) handleRepoLog(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}

	revset := strings.TrimSpace(r.URL.Query().Get("revset"))
	if revset == "" {
		revset = repo.DefaultRevset
	}

	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit must be an integer")
			return
		}
		if parsed > 0 {
			limit = parsed
		}
	}
	if limit > 500 {
		limit = 500
	}

	commits, err := s.jjClient.Log(r.Context(), repo.Path, revset, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	counts, err := s.store.UnresolvedCountsByChange(r.Context(), repo.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	for i := range commits {
		commits[i].UnresolvedCount = counts[commits[i].ChangeID]
	}

	writeJSON(w, http.StatusOK, map[string]any{"commits": commits})
}

func (s *Server) handleCommitInfo(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	commitID := r.PathValue("commitId")

	commit, files, err := s.jjClient.CommitInfo(r.Context(), repo.Path, commitID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	threads, err := s.store.ListThreads(r.Context(), db.ListThreadsFilter{
		RepoID:   repo.ID,
		ChangeID: commit.ChangeID,
		Status:   "all",
	})
	if err != nil {
		mapError(w, err)
		return
	}
	unresolved, resolved := 0, 0
	for _, thread := range threads {
		if thread.Status == "resolved" {
			resolved++
		} else {
			unresolved++
		}
	}
	commit.UnresolvedCount = unresolved

	writeJSON(w, http.StatusOK, map[string]any{
		"commit":           commit,
		"files":            files,
		"unresolved_count": unresolved,
		"resolved_count":   resolved,
	})
}

func (s *Server) handleCommitDiff(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	commitID := r.PathValue("commitId")

	contextLines := 3
	if raw := strings.TrimSpace(r.URL.Query().Get("context")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "context must be an integer")
			return
		}
		if parsed < 0 {
			writeError(w, http.StatusBadRequest, "context must not be negative")
			return
		}
		contextLines = parsed
	}
	filePath := r.URL.Query().Get("file")

	commit, _, err := s.jjClient.CommitInfo(r.Context(), repo.Path, commitID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	counts, err := s.store.UnresolvedCountsByChange(r.Context(), repo.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	commit.UnresolvedCount = counts[commit.ChangeID]

	files, err := s.jjClient.Diff(r.Context(), repo.Path, commitID, filePath, contextLines)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"commit": commit,
		"files":  files,
	})
}

func (s *Server) writeJJWriteResult(w http.ResponseWriter, repoID, output string) {
	s.broker.Publish(events.Event{Type: "repo_updated", RepoID: repoID})
	writeJSON(w, http.StatusOK, map[string]any{"output": output})
}

type setBookmarkRequest struct {
	Name           string `json:"name"`
	Revision       string `json:"revision"`
	AllowBackwards bool   `json:"allow_backwards"`
}

func (s *Server) handleSetBookmark(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req setBookmarkRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	output, err := s.jjClient.SetBookmark(r.Context(), repo.Path, req.Name, req.Revision, req.AllowBackwards)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	output, err := s.jjClient.DeleteBookmark(r.Context(), repo.Path, r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

type squashRequest struct {
	Revision string `json:"revision"`
	Into     string `json:"into"`
	Message  string `json:"message"`
}

func (s *Server) handleSquash(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req squashRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	output, err := s.jjClient.Squash(r.Context(), repo.Path, req.Revision, req.Into, req.Message)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

type describeRequest struct {
	Revision    string  `json:"revision"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
}

func (s *Server) handleDescribeCommit(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req describeRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	if req.Title == nil && req.Description == nil {
		writeError(w, http.StatusBadRequest, "title or description is required")
		return
	}
	if req.Title != nil && req.Description != nil {
		writeError(w, http.StatusBadRequest, "provide either title or description, not both")
		return
	}

	var (
		output string
		err    error
	)
	if req.Title != nil {
		output, err = s.jjClient.SetCommitTitle(r.Context(), repo.Path, req.Revision, *req.Title)
	} else {
		output, err = s.jjClient.Describe(r.Context(), repo.Path, req.Revision, *req.Description)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

type gitRemoteRequest struct {
	Remote string `json:"remote"`
}

func (s *Server) handleGitFetch(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req gitRemoteRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	output, err := s.jjClient.GitFetch(r.Context(), repo.Path, req.Remote)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

func (s *Server) handleGitPull(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req gitRemoteRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	output, err := s.jjClient.GitPull(r.Context(), repo.Path, req.Remote)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}

type gitPushRequest struct {
	Bookmark string `json:"bookmark"`
	ChangeID string `json:"change_id"`
	Remote   string `json:"remote"`
	AllowNew bool   `json:"allow_new"`
}

func (s *Server) handleGitPush(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}
	var req gitPushRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	output, err := s.jjClient.GitPush(r.Context(), repo.Path, req.Bookmark, req.ChangeID, req.Remote, req.AllowNew)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJJWriteResult(w, repo.ID, output)
}
