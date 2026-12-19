package db

import "errors"

var (
	// ErrRepoNotFound is returned when a repository cannot be found.
	ErrRepoNotFound = errors.New("repository not found")
	// ErrThreadNotFound is returned when a comment thread cannot be found.
	ErrThreadNotFound = errors.New("comment thread not found")
	// ErrCommentNotFound is returned when a comment cannot be found.
	ErrCommentNotFound = errors.New("comment not found")
	// ErrLastCommentInThread is returned when deleting the only remaining
	// comment of a thread. Callers should delete the thread explicitly.
	ErrLastCommentInThread = errors.New("cannot delete the only comment in a thread; delete the thread instead")
)
