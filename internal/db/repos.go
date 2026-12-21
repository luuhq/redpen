package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"redpen/internal/repoinfo"
)

// Repository represents a registered Jujutsu repository.
type Repository struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	SharedRepoPath  string `json:"shared_repo_path"`
	WorkspaceName   string `json:"workspace_name"`
	DefaultRevset   string `json:"default_revset"`
	UnresolvedCount int    `json:"unresolved_count"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// RepoIdentity carries the canonical shared repository storage path and jj
// workspace name for a registered workspace path.
type RepoIdentity struct {
	SharedRepoPath string
	WorkspaceName  string
}

const repoSelect = `SELECT
	r.id,
	r.name,
	r.path,
	r.shared_repo_path,
	r.workspace_name,
	r.default_revset,
	r.created_at,
	r.updated_at,
	COALESCE((
		SELECT COUNT(*)
		FROM comment_threads t
		JOIN repositories tr ON tr.id = t.repo_id
		WHERE tr.shared_repo_path = r.shared_repo_path AND t.status = 'unresolved'
	), 0)
FROM repositories r`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRepo(scanner rowScanner) (*Repository, error) {
	var repo Repository
	err := scanner.Scan(
		&repo.ID,
		&repo.Name,
		&repo.Path,
		&repo.SharedRepoPath,
		&repo.WorkspaceName,
		&repo.DefaultRevset,
		&repo.CreatedAt,
		&repo.UpdatedAt,
		&repo.UnresolvedCount,
	)
	if err != nil {
		return nil, err
	}
	return &repo, nil
}

// CreateRepo registers a repository. The path is normalized (cleaned and
// symlinks resolved when possible); an empty name defaults to the base name
// of the normalized path. Without a known jj identity, the normalized path is
// used as the shared repository path.
func (s *Store) CreateRepo(ctx context.Context, name, path, defaultRevset string) (*Repository, error) {
	return s.CreateRepoWithIdentity(ctx, name, path, defaultRevset, RepoIdentity{})
}

// CreateRepoWithIdentity registers a jj workspace together with its canonical
// shared repository storage path and workspace name.
func (s *Store) CreateRepoWithIdentity(ctx context.Context, name, path, defaultRevset string, identity RepoIdentity) (*Repository, error) {
	normalizedPath, err := normalizePath(path)
	if err != nil {
		return nil, err
	}
	sharedRepoPath, workspaceName, err := normalizeIdentity(normalizedPath, identity)
	if err != nil {
		return nil, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(normalizedPath)
	}

	id := uuid.NewString()
	now := nowString()

	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO repositories (
			id, name, path, shared_repo_path, workspace_name, default_revset, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, normalizedPath, sharedRepoPath, workspaceName, defaultRevset, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create repository: %w", err)
	}

	return s.GetRepo(ctx, id)
}

// ListRepos returns all registered repositories ordered by name. Each
// repository includes its unresolved thread count.
func (s *Store) ListRepos(ctx context.Context) ([]*Repository, error) {
	rows, err := s.DB.QueryContext(ctx, repoSelect+`
		ORDER BY r.name COLLATE NOCASE, r.path`)
	if err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	defer rows.Close()

	repos := make([]*Repository, 0)
	for rows.Next() {
		repo, err := scanRepo(rows)
		if err != nil {
			return nil, fmt.Errorf("scan repository: %w", err)
		}
		repos = append(repos, repo)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate repositories: %w", err)
	}
	return repos, nil
}

// GetRepo returns a repository by its ID.
func (s *Store) GetRepo(ctx context.Context, id string) (*Repository, error) {
	return s.getRepoBy(ctx, "r.id = ?", id)
}

// FindRepoByIdentifier finds a repository by exact ID, exact name, exact
// normalized path, or nearest registered parent path when identifier is a
// subdirectory inside a registered repository.
func (s *Store) FindRepoByIdentifier(ctx context.Context, identifier string) (*Repository, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, ErrRepoNotFound
	}

	if repo, err := s.getRepoBy(ctx, "r.id = ?", identifier); err == nil {
		return repo, nil
	} else if !errors.Is(err, ErrRepoNotFound) {
		return nil, err
	}

	if repo, err := s.getRepoBy(ctx, "r.name = ?", identifier); err == nil {
		return repo, nil
	} else if !errors.Is(err, ErrRepoNotFound) {
		return nil, err
	}

	normalized, err := normalizePath(identifier)
	if err != nil {
		return nil, ErrRepoNotFound
	}

	if repo, err := s.getRepoBy(ctx, "r.path = ?", normalized); err == nil {
		return repo, nil
	} else if !errors.Is(err, ErrRepoNotFound) {
		return nil, err
	}

	repos, err := s.ListRepos(ctx)
	if err != nil {
		return nil, err
	}

	var best *Repository
	for _, candidate := range repos {
		rel, err := filepath.Rel(candidate.Path, normalized)
		if err != nil {
			continue
		}
		if rel == "." {
			return candidate, nil
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		// A proper child directory: prefer the deepest/most specific repo.
		if best == nil || len(candidate.Path) > len(best.Path) {
			best = candidate
		}
	}
	if best != nil {
		return best, nil
	}

	// The path may be inside an unregistered workspace whose shared repository
	// is registered through another workspace (for example a sibling created
	// by `jj workspace add`). Resolve the workspace's shared repo pointer and
	// match it against registered repositories.
	if workspaceRoot, err := repoinfo.FindWorkspaceRoot(normalized); err == nil {
		if sharedPath, err := repoinfo.SharedRepoPath(workspaceRoot); err == nil {
			repo, err := s.getRepoBy(ctx,
				"r.shared_repo_path = ? ORDER BY CASE WHEN r.workspace_name = 'default' THEN 0 ELSE 1 END, r.name COLLATE NOCASE, r.path",
				sharedPath,
			)
			if err == nil {
				return repo, nil
			}
			if !errors.Is(err, ErrRepoNotFound) {
				return nil, err
			}
		}
	}
	return nil, ErrRepoNotFound
}

// UpdateRepo updates a repository's display name, path, and default revset,
// deriving its shared repository path from the new path.
func (s *Store) UpdateRepo(ctx context.Context, id, name, path, defaultRevset string) (*Repository, error) {
	return s.UpdateRepoWithIdentity(ctx, id, name, path, defaultRevset, &RepoIdentity{SharedRepoPath: path})
}

// UpdateRepoWithIdentity updates a registered workspace. A nil identity keeps
// the existing shared repository path and workspace name (for metadata-only
// edits); a non-nil identity replaces them.
func (s *Store) UpdateRepoWithIdentity(ctx context.Context, id, name, path, defaultRevset string, identity *RepoIdentity) (*Repository, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("repository name must not be empty")
	}
	normalizedPath, err := normalizePath(path)
	if err != nil {
		return nil, err
	}

	existing, err := s.GetRepo(ctx, id)
	if err != nil {
		return nil, err
	}
	sharedRepoPath := existing.SharedRepoPath
	workspaceName := existing.WorkspaceName
	if identity != nil {
		sharedRepoPath, workspaceName, err = normalizeIdentity(normalizedPath, *identity)
		if err != nil {
			return nil, err
		}
	}
	if sharedRepoPath == "" {
		sharedRepoPath = normalizedPath
	}

	result, err := s.DB.ExecContext(ctx, `
		UPDATE repositories
		SET name = ?, path = ?, shared_repo_path = ?, workspace_name = ?, default_revset = ?, updated_at = ?
		WHERE id = ?`,
		name, normalizedPath, sharedRepoPath, workspaceName, defaultRevset, nowString(), id,
	)
	if err != nil {
		return nil, fmt.Errorf("update repository: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update repository rows affected: %w", err)
	}
	if affected == 0 {
		return nil, ErrRepoNotFound
	}
	return s.GetRepo(ctx, id)
}

// DeleteRepo unregisters a workspace. When other registered workspaces share
// the same underlying jj repository, its threads are reassigned to a remaining
// workspace so shared review comments survive. When the last workspace for a
// shared repository is removed, its threads and comments are deleted via
// ON DELETE CASCADE.
func (s *Store) DeleteRepo(ctx context.Context, id string) error {
	repo, err := s.GetRepo(ctx, id)
	if err != nil {
		return err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete repository transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var replacementID string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM repositories
		WHERE shared_repo_path = ? AND id <> ?
		ORDER BY CASE WHEN workspace_name = 'default' THEN 0 ELSE 1 END, created_at ASC, id ASC
		LIMIT 1`,
		repo.SharedRepoPath, id,
	).Scan(&replacementID)
	switch {
	case err == nil:
		if _, err := tx.ExecContext(ctx, `
			UPDATE comment_threads SET repo_id = ? WHERE repo_id = ?`,
			replacementID, id,
		); err != nil {
			return fmt.Errorf("reassign shared comment threads: %w", err)
		}
	case errors.Is(err, sql.ErrNoRows):
		// Last registered workspace for this shared repository; cascade deletes.
	default:
		return fmt.Errorf("find replacement workspace: %w", err)
	}

	result, err := tx.ExecContext(ctx, `DELETE FROM repositories WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete repository: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete repository rows affected: %w", err)
	}
	if affected == 0 {
		return ErrRepoNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete repository transaction: %w", err)
	}
	return nil
}

func (s *Store) getRepoBy(ctx context.Context, where string, args ...any) (*Repository, error) {
	repo, err := scanRepo(s.DB.QueryRowContext(ctx, repoSelect+" WHERE "+where+" LIMIT 1", args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRepoNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get repository: %w", err)
	}
	return repo, nil
}

func normalizeIdentity(normalizedPath string, identity RepoIdentity) (string, string, error) {
	sharedPath := strings.TrimSpace(identity.SharedRepoPath)
	if sharedPath == "" {
		sharedPath = normalizedPath
	} else {
		normalized, err := normalizePath(sharedPath)
		if err != nil {
			return "", "", err
		}
		sharedPath = normalized
	}
	workspaceName := strings.TrimSpace(identity.WorkspaceName)
	return sharedPath, workspaceName, nil
}

// normalizePath cleans a path, resolves symlinks when the path exists, and
// falls back to an absolute path when symlink resolution is not possible.
func normalizePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path must not be empty")
	}

	cleaned := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = resolved
	} else if abs, absErr := filepath.Abs(cleaned); absErr == nil {
		cleaned = abs
	}
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	return filepath.Clean(cleaned), nil
}
