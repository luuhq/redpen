package api

import (
	"net/http"
	"os"
	"strings"

	"redpen/internal/db"
	"redpen/internal/events"
)

type repoResponse struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	SharedRepoPath  string `json:"shared_repo_path"`
	WorkspaceName   string `json:"workspace_name"`
	DefaultRevset   string `json:"default_revset"`
	UnresolvedCount int    `json:"unresolved_count"`
	Exists          bool   `json:"exists"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

func toRepoResponse(repo *db.Repository) repoResponse {
	_, statErr := os.Stat(repo.Path)
	return repoResponse{
		ID:              repo.ID,
		Name:            repo.Name,
		Path:            repo.Path,
		SharedRepoPath:  repo.SharedRepoPath,
		WorkspaceName:   repo.WorkspaceName,
		DefaultRevset:   repo.DefaultRevset,
		UnresolvedCount: repo.UnresolvedCount,
		Exists:          statErr == nil,
		CreatedAt:       repo.CreatedAt,
		UpdatedAt:       repo.UpdatedAt,
	}
}

func (s *Server) publishRepoUpdated(repoID, sharedRepoPath string) {
	s.broker.Publish(events.Event{
		Type:           "repo_updated",
		RepoID:         repoID,
		SharedRepoPath: sharedRepoPath,
	})
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.store.ListRepos(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	resp := make([]repoResponse, 0, len(repos))
	for _, repo := range repos {
		resp = append(resp, toRepoResponse(repo))
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": resp})
}

type createRepoRequest struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	DefaultRevset string `json:"default_revset"`
}

func (s *Server) handleCreateRepo(w http.ResponseWriter, r *http.Request) {
	var req createRepoRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}
	if strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "path must not be empty")
		return
	}

	info, err := s.jjClient.InspectWorkspace(r.Context(), req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	repo, err := s.store.CreateRepoWithIdentity(
		r.Context(),
		req.Name,
		info.WorkspaceRoot,
		strings.TrimSpace(req.DefaultRevset),
		db.RepoIdentity{SharedRepoPath: info.SharedRepoPath, WorkspaceName: info.WorkspaceName},
	)
	if err != nil {
		mapError(w, err)
		return
	}

	s.publishRepoUpdated(repo.ID, repo.SharedRepoPath)
	writeJSON(w, http.StatusCreated, toRepoResponse(repo))
}

type updateRepoRequest struct {
	Name          *string `json:"name"`
	Path          *string `json:"path"`
	DefaultRevset *string `json:"default_revset"`
}

func (s *Server) handleUpdateRepo(w http.ResponseWriter, r *http.Request) {
	repoID := r.PathValue("repoId")
	existing, err := s.store.GetRepo(r.Context(), repoID)
	if err != nil {
		mapError(w, err)
		return
	}

	var req updateRepoRequest
	if err := decodeJSON(r, &req); err != nil {
		mapError(w, err)
		return
	}

	name := existing.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "name must not be empty")
			return
		}
	}
	path := existing.Path
	var identity *db.RepoIdentity
	if req.Path != nil {
		trimmedPath := strings.TrimSpace(*req.Path)
		if trimmedPath == "" {
			writeError(w, http.StatusBadRequest, "path must not be empty")
			return
		}
		info, err := s.jjClient.InspectWorkspace(r.Context(), trimmedPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		path = info.WorkspaceRoot
		identity = &db.RepoIdentity{SharedRepoPath: info.SharedRepoPath, WorkspaceName: info.WorkspaceName}
	}
	defaultRevset := existing.DefaultRevset
	if req.DefaultRevset != nil {
		defaultRevset = strings.TrimSpace(*req.DefaultRevset)
	}

	repo, err := s.store.UpdateRepoWithIdentity(r.Context(), repoID, name, path, defaultRevset, identity)
	if err != nil {
		mapError(w, err)
		return
	}

	s.publishRepoUpdated(repo.ID, repo.SharedRepoPath)
	writeJSON(w, http.StatusOK, toRepoResponse(repo))
}

func (s *Server) handleDeleteRepo(w http.ResponseWriter, r *http.Request) {
	repoID := r.PathValue("repoId")
	existing, err := s.store.GetRepo(r.Context(), repoID)
	if err != nil {
		mapError(w, err)
		return
	}
	if err := s.store.DeleteRepo(r.Context(), repoID); err != nil {
		mapError(w, err)
		return
	}
	s.publishRepoUpdated(repoID, existing.SharedRepoPath)
	w.WriteHeader(http.StatusNoContent)
}
