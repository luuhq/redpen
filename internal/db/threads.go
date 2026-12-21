package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Thread represents a comment thread anchored to a commit and optionally to a
// file and line range.
type Thread struct {
	ID             string  `json:"id"`
	RepoID         string  `json:"repo_id"`
	RepoName       string  `json:"repo_name,omitempty"`
	RepoPath       string  `json:"repo_path,omitempty"`
	SharedRepoPath string  `json:"shared_repo_path,omitempty"`
	ChangeID       string  `json:"change_id"`
	CommitID       string  `json:"commit_id"`
	FilePath       string  `json:"file_path"`
	Side           string  `json:"side"`
	StartLine      *int    `json:"start_line,omitempty"`
	EndLine        *int    `json:"end_line,omitempty"`
	LineSnippet    string  `json:"line_snippet"`
	Status         string  `json:"status"`
	ResolvedBy     string  `json:"resolved_by"`
	ResolvedAt     *string `json:"resolved_at,omitempty"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// Comment is a single message in a thread.
type Comment struct {
	ID         string `json:"id"`
	ThreadID   string `json:"thread_id"`
	AuthorType string `json:"author_type"`
	AuthorName string `json:"author_name"`
	Body       string `json:"body"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// ThreadWithComments is a thread together with its ordered comments.
type ThreadWithComments struct {
	Thread
	Comments []Comment `json:"comments"`
}

// CreateThreadInput describes a new thread and its initial comment.
type CreateThreadInput struct {
	RepoID      string
	ChangeID    string
	CommitID    string
	FilePath    string
	Side        string
	StartLine   *int
	EndLine     *int
	LineSnippet string
	Body        string
	AuthorType  string
	AuthorName  string
}

// ListThreadsFilter filters threads by repository, change ID, commit ID, and
// status. Change and commit IDs support prefix matching.
type ListThreadsFilter struct {
	RepoID   string
	ChangeID string
	CommitID string
	Status   string // "unresolved", "resolved", "all", or "" (all)
}

const threadSelect = `SELECT
	t.id,
	t.repo_id,
	r.name,
	r.path,
	r.shared_repo_path,
	t.change_id,
	t.commit_id,
	t.file_path,
	t.side,
	t.start_line,
	t.end_line,
	t.line_snippet,
	t.status,
	t.resolved_by,
	t.resolved_at,
	t.created_at,
	t.updated_at
FROM comment_threads t
JOIN repositories r ON r.id = t.repo_id`

func scanThread(scanner rowScanner) (*Thread, error) {
	var (
		thread     Thread
		startLine  sql.NullInt64
		endLine    sql.NullInt64
		resolvedAt sql.NullString
	)
	err := scanner.Scan(
		&thread.ID,
		&thread.RepoID,
		&thread.RepoName,
		&thread.RepoPath,
		&thread.SharedRepoPath,
		&thread.ChangeID,
		&thread.CommitID,
		&thread.FilePath,
		&thread.Side,
		&startLine,
		&endLine,
		&thread.LineSnippet,
		&thread.Status,
		&thread.ResolvedBy,
		&resolvedAt,
		&thread.CreatedAt,
		&thread.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if startLine.Valid {
		value := int(startLine.Int64)
		thread.StartLine = &value
	}
	if endLine.Valid {
		value := int(endLine.Int64)
		thread.EndLine = &value
	}
	if resolvedAt.Valid {
		value := resolvedAt.String
		thread.ResolvedAt = &value
	}
	return &thread, nil
}

// CreateThread creates a thread and its initial comment in a single
// transaction.
func (s *Store) CreateThread(ctx context.Context, input CreateThreadInput) (*ThreadWithComments, error) {
	if strings.TrimSpace(input.RepoID) == "" {
		return nil, fmt.Errorf("repo id must not be empty")
	}

	side := strings.TrimSpace(input.Side)
	if side == "" {
		if strings.TrimSpace(input.FilePath) == "" {
			side = "commit"
		} else {
			side = "file"
		}
	}
	authorType := strings.TrimSpace(input.AuthorType)
	if authorType == "" {
		authorType = "user"
	}
	authorName := strings.TrimSpace(input.AuthorName)
	if authorName == "" {
		authorName = "user"
	}

	threadID := uuid.NewString()
	commentID := uuid.NewString()
	now := nowString()

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create thread transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO comment_threads (
			id, repo_id, change_id, commit_id, file_path, side,
			start_line, end_line, line_snippet, status, resolved_by,
			resolved_at, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'unresolved', '', NULL, ?, ?)`,
		threadID,
		input.RepoID,
		input.ChangeID,
		input.CommitID,
		input.FilePath,
		side,
		input.StartLine,
		input.EndLine,
		input.LineSnippet,
		now,
		now,
	)
	if err != nil {
		return nil, fmt.Errorf("create comment thread: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO comments (id, thread_id, author_type, author_name, body, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		commentID, threadID, authorType, authorName, input.Body, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create initial comment: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create thread transaction: %w", err)
	}

	return s.GetThread(ctx, threadID)
}

// GetThread returns a thread and its comments.
func (s *Store) GetThread(ctx context.Context, threadID string) (*ThreadWithComments, error) {
	thread, err := scanThread(s.DB.QueryRowContext(ctx, threadSelect+" WHERE t.id = ?", threadID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrThreadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get comment thread: %w", err)
	}

	comments, err := s.loadComments(ctx, threadID)
	if err != nil {
		return nil, err
	}
	return &ThreadWithComments{Thread: *thread, Comments: comments}, nil
}

// ListThreads returns threads matching filter, including repo name/path and
// ordered comments.
func (s *Store) ListThreads(ctx context.Context, filter ListThreadsFilter) ([]*ThreadWithComments, error) {
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	switch status {
	case "", "all":
		status = ""
	case "unresolved", "resolved":
	default:
		return nil, fmt.Errorf("invalid thread status %q", filter.Status)
	}

	query := threadSelect
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 6)

	if filter.RepoID != "" {
		conditions = append(conditions, "t.repo_id IN (SELECT id FROM repositories WHERE shared_repo_path = (SELECT shared_repo_path FROM repositories WHERE id = ?))")
		args = append(args, filter.RepoID)
	}
	if changeID := strings.TrimSpace(filter.ChangeID); changeID != "" {
		conditions = append(conditions, "substr(t.change_id, 1, length(?)) = ?")
		args = append(args, changeID, changeID)
	}
	if commitID := strings.TrimSpace(filter.CommitID); commitID != "" {
		conditions = append(conditions, "substr(t.commit_id, 1, length(?)) = ?")
		args = append(args, commitID, commitID)
	}
	if status != "" {
		conditions = append(conditions, "t.status = ?")
		args = append(args, status)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY t.created_at DESC, t.rowid DESC"

	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list comment threads: %w", err)
	}
	defer rows.Close()

	threads := make([]*ThreadWithComments, 0)
	for rows.Next() {
		thread, err := scanThread(rows)
		if err != nil {
			return nil, fmt.Errorf("scan comment thread: %w", err)
		}
		threads = append(threads, &ThreadWithComments{Thread: *thread})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate comment threads: %w", err)
	}
	// Release the single database connection before loading comments.
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close comment thread rows: %w", err)
	}

	for _, thread := range threads {
		comments, err := s.loadComments(ctx, thread.ID)
		if err != nil {
			return nil, err
		}
		thread.Comments = comments
	}
	return threads, nil
}

// AddReply appends a comment to a thread and updates the thread timestamp.
func (s *Store) AddReply(ctx context.Context, threadID, authorType, authorName, body string) (*ThreadWithComments, error) {
	authorType = strings.TrimSpace(authorType)
	if authorType == "" {
		authorType = "user"
	}
	authorName = strings.TrimSpace(authorName)
	if authorName == "" {
		authorName = "user"
	}

	now := nowString()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin reply transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `
		UPDATE comment_threads SET updated_at = ? WHERE id = ?`,
		now, threadID,
	)
	if err != nil {
		return nil, fmt.Errorf("touch comment thread: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("touch comment thread rows affected: %w", err)
	}
	if affected == 0 {
		return nil, ErrThreadNotFound
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO comments (id, thread_id, author_type, author_name, body, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), threadID, authorType, authorName, body, now, now,
	)
	if err != nil {
		return nil, fmt.Errorf("add comment reply: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit reply transaction: %w", err)
	}

	return s.GetThread(ctx, threadID)
}

// SetThreadStatus resolves or reopens a thread.
func (s *Store) SetThreadStatus(ctx context.Context, threadID, status, resolvedBy string) (*ThreadWithComments, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "unresolved" && status != "resolved" {
		return nil, fmt.Errorf("invalid thread status %q", status)
	}

	now := nowString()
	var resolvedAt any
	if status == "resolved" {
		resolvedAt = now
		resolvedBy = strings.TrimSpace(resolvedBy)
		if resolvedBy == "" {
			resolvedBy = "user"
		}
	} else {
		resolvedAt = nil
		resolvedBy = ""
	}

	result, err := s.DB.ExecContext(ctx, `
		UPDATE comment_threads
		SET status = ?, resolved_by = ?, resolved_at = ?, updated_at = ?
		WHERE id = ?`,
		status, resolvedBy, resolvedAt, now, threadID,
	)
	if err != nil {
		return nil, fmt.Errorf("set thread status: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("set thread status rows affected: %w", err)
	}
	if affected == 0 {
		return nil, ErrThreadNotFound
	}

	return s.GetThread(ctx, threadID)
}

// DeleteThread deletes a thread and all of its comments.
func (s *Store) DeleteThread(ctx context.Context, threadID string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM comment_threads WHERE id = ?`, threadID)
	if err != nil {
		return fmt.Errorf("delete comment thread: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete comment thread rows affected: %w", err)
	}
	if affected == 0 {
		return ErrThreadNotFound
	}
	return nil
}

// UpdateComment replaces a comment's body.
func (s *Store) UpdateComment(ctx context.Context, commentID, body string) (*Comment, error) {
	result, err := s.DB.ExecContext(ctx, `
		UPDATE comments SET body = ?, updated_at = ? WHERE id = ?`,
		body, nowString(), commentID,
	)
	if err != nil {
		return nil, fmt.Errorf("update comment: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update comment rows affected: %w", err)
	}
	if affected == 0 {
		return nil, ErrCommentNotFound
	}
	return s.getComment(ctx, commentID)
}

// DeleteComment deletes a single comment. If it is the only remaining comment
// in its thread, ErrLastCommentInThread is returned so callers can explicitly
// delete the thread instead.
func (s *Store) DeleteComment(ctx context.Context, commentID string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete comment transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var threadID string
	err = tx.QueryRowContext(ctx, `SELECT thread_id FROM comments WHERE id = ?`, commentID).Scan(&threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCommentNotFound
	}
	if err != nil {
		return fmt.Errorf("find comment thread: %w", err)
	}

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE thread_id = ?`, threadID).Scan(&count); err != nil {
		return fmt.Errorf("count thread comments: %w", err)
	}
	if count <= 1 {
		return ErrLastCommentInThread
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM comments WHERE id = ?`, commentID); err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE comment_threads SET updated_at = ? WHERE id = ?`, nowString(), threadID); err != nil {
		return fmt.Errorf("touch comment thread after delete: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete comment transaction: %w", err)
	}
	return nil
}

// UnresolvedCountsByChange returns unresolved thread counts keyed by change ID
// for a repository.
func (s *Store) UnresolvedCountsByChange(ctx context.Context, repoID string) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT t.change_id, COUNT(*)
		FROM comment_threads t
		JOIN repositories r ON r.id = t.repo_id
		WHERE r.shared_repo_path = (SELECT shared_repo_path FROM repositories WHERE id = ?)
			AND t.status = 'unresolved'
		GROUP BY t.change_id`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("count unresolved threads by change: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var changeID string
		var count int
		if err := rows.Scan(&changeID, &count); err != nil {
			return nil, fmt.Errorf("scan unresolved thread count: %w", err)
		}
		counts[changeID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate unresolved thread counts: %w", err)
	}
	return counts, nil
}

func (s *Store) loadComments(ctx context.Context, threadID string) ([]Comment, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, thread_id, author_type, author_name, body, created_at, updated_at
		FROM comments
		WHERE thread_id = ?
		ORDER BY created_at ASC, rowid ASC`,
		threadID,
	)
	if err != nil {
		return nil, fmt.Errorf("load thread comments: %w", err)
	}
	defer rows.Close()

	comments := make([]Comment, 0)
	for rows.Next() {
		var comment Comment
		if err := rows.Scan(
			&comment.ID,
			&comment.ThreadID,
			&comment.AuthorType,
			&comment.AuthorName,
			&comment.Body,
			&comment.CreatedAt,
			&comment.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan thread comment: %w", err)
		}
		comments = append(comments, comment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate thread comments: %w", err)
	}
	return comments, nil
}

func (s *Store) getComment(ctx context.Context, commentID string) (*Comment, error) {
	var comment Comment
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, thread_id, author_type, author_name, body, created_at, updated_at
		FROM comments
		WHERE id = ?`,
		commentID,
	).Scan(
		&comment.ID,
		&comment.ThreadID,
		&comment.AuthorType,
		&comment.AuthorName,
		&comment.Body,
		&comment.CreatedAt,
		&comment.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCommentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get comment: %w", err)
	}
	return &comment, nil
}
