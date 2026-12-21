package api

import (
	"net/http"
	"strings"

	"redpen/internal/db"
	"redpen/internal/events"
)

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}

	query := r.URL.Query()
	status := strings.ToLower(strings.TrimSpace(query.Get("status")))
	switch status {
	case "", "all", "unresolved", "resolved":
	default:
		writeError(w, http.StatusBadRequest, `status must be one of "unresolved", "resolved", or "all"`)
		return
	}

	threads, err := s.store.ListThreads(r.Context(), db.ListThreadsFilter{
		RepoID:   repo.ID,
		ChangeID: strings.TrimSpace(query.Get("change_id")),
		CommitID: strings.TrimSpace(query.Get("commit_id")),
		Status:   status,
	})
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

type createThreadRequest struct {
	ChangeID    string `json:"change_id"`
	CommitID    string `json:"commit_id"`
	FilePath    string `json:"file_path"`
	Side        string `json:"side"`
	StartLine   *int   `json:"start_line"`
	EndLine     *int   `json:"end_line"`
	LineSnippet string `json:"line_snippet"`
	Body        string `json:"body"`
	AuthorType  string `json:"author_type"`
	AuthorName  string `json:"author_name"`
}

func (s *Server) handleCreateThread(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.lookupRepo(w, r)
	if !ok {
		return
	}

	var req createThreadRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	if strings.TrimSpace(req.ChangeID) == "" {
		writeError(w, http.StatusBadRequest, "change_id must not be empty")
		return
	}
	if strings.TrimSpace(req.CommitID) == "" {
		writeError(w, http.StatusBadRequest, "commit_id must not be empty")
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		writeError(w, http.StatusBadRequest, "body must not be empty")
		return
	}
	side := strings.TrimSpace(req.Side)
	switch side {
	case "", "new", "old", "file", "commit":
	default:
		writeError(w, http.StatusBadRequest, `side must be one of "new", "old", "file", or "commit"`)
		return
	}
	if req.StartLine != nil && req.EndLine != nil && *req.EndLine < *req.StartLine {
		writeError(w, http.StatusBadRequest, "end_line must be greater than or equal to start_line")
		return
	}

	authorType := strings.TrimSpace(req.AuthorType)
	if authorType == "" {
		authorType = "user"
	}
	if authorType != "user" && authorType != "agent" {
		writeError(w, http.StatusBadRequest, `author_type must be "user" or "agent"`)
		return
	}
	authorName := strings.TrimSpace(req.AuthorName)
	if authorName == "" {
		authorName = "user"
	}

	thread, err := s.store.CreateThread(r.Context(), db.CreateThreadInput{
		RepoID:      repo.ID,
		ChangeID:    strings.TrimSpace(req.ChangeID),
		CommitID:    strings.TrimSpace(req.CommitID),
		FilePath:    req.FilePath,
		Side:        side,
		StartLine:   req.StartLine,
		EndLine:     req.EndLine,
		LineSnippet: req.LineSnippet,
		Body:        req.Body,
		AuthorType:  authorType,
		AuthorName:  authorName,
	})
	if err != nil {
		mapError(w, err)
		return
	}

	s.broker.Publish(events.Event{
		Type:           "thread_created",
		RepoID:         thread.RepoID,
		SharedRepoPath: thread.SharedRepoPath,
		ThreadID:       thread.ID,
		ChangeID:       thread.ChangeID,
	})
	writeJSON(w, http.StatusCreated, thread)
}

type addReplyRequest struct {
	Body       string `json:"body"`
	AuthorType string `json:"author_type"`
	AuthorName string `json:"author_name"`
}

func (s *Server) handleAddReply(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("threadId")

	var req addReplyRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		writeError(w, http.StatusBadRequest, "body must not be empty")
		return
	}

	authorType := strings.TrimSpace(req.AuthorType)
	if authorType == "" {
		authorType = "user"
	}
	if authorType != "user" && authorType != "agent" {
		writeError(w, http.StatusBadRequest, `author_type must be "user" or "agent"`)
		return
	}
	authorName := strings.TrimSpace(req.AuthorName)
	if authorName == "" {
		authorName = "user"
	}

	thread, err := s.store.AddReply(r.Context(), threadID, authorType, authorName, req.Body)
	if err != nil {
		mapError(w, err)
		return
	}

	s.broker.Publish(events.Event{
		Type:           "comment_added",
		RepoID:         thread.RepoID,
		SharedRepoPath: thread.SharedRepoPath,
		ThreadID:       thread.ID,
		ChangeID:       thread.ChangeID,
	})
	writeJSON(w, http.StatusCreated, thread)
}

type updateThreadRequest struct {
	Status     string `json:"status"`
	ResolvedBy string `json:"resolved_by"`
}

func (s *Server) handleUpdateThread(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("threadId")

	var req updateThreadRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "resolved" && status != "unresolved" {
		writeError(w, http.StatusBadRequest, `status must be "resolved" or "unresolved"`)
		return
	}
	resolvedBy := strings.TrimSpace(req.ResolvedBy)
	if status == "resolved" && resolvedBy == "" {
		resolvedBy = "user"
	}

	thread, err := s.store.SetThreadStatus(r.Context(), threadID, status, resolvedBy)
	if err != nil {
		mapError(w, err)
		return
	}

	s.broker.Publish(events.Event{
		Type:           "thread_updated",
		RepoID:         thread.RepoID,
		SharedRepoPath: thread.SharedRepoPath,
		ThreadID:       thread.ID,
		ChangeID:       thread.ChangeID,
	})
	writeJSON(w, http.StatusOK, thread)
}

func (s *Server) handleDeleteThread(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("threadId")

	thread, err := s.store.GetThread(r.Context(), threadID)
	if err != nil {
		mapError(w, err)
		return
	}
	if err := s.store.DeleteThread(r.Context(), threadID); err != nil {
		mapError(w, err)
		return
	}

	s.broker.Publish(events.Event{
		Type:           "thread_deleted",
		RepoID:         thread.RepoID,
		SharedRepoPath: thread.SharedRepoPath,
		ThreadID:       thread.ID,
		ChangeID:       thread.ChangeID,
	})
	w.WriteHeader(http.StatusNoContent)
}

type updateCommentRequest struct {
	Body string `json:"body"`
}

func (s *Server) handleUpdateComment(w http.ResponseWriter, r *http.Request) {
	commentID := r.PathValue("commentId")

	var req updateCommentRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		writeError(w, http.StatusBadRequest, "body must not be empty")
		return
	}

	comment, err := s.store.UpdateComment(r.Context(), commentID, req.Body)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	commentID := r.PathValue("commentId")
	if err := s.store.DeleteComment(r.Context(), commentID); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
