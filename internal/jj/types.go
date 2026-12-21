// Package jj provides a client for browsing and performing basic write
// operations on the Jujutsu (jj) version control system together with a parser
// for unified git diffs.
package jj

// Commit is a single entry from `jj log`, serialized by JJ's json() template
// helper. UnresolvedCount is not populated by jj itself; callers typically
// enrich it from the comment store.
type Commit struct {
	ChangeID           string   `json:"change_id"`
	ChangeIDShort      string   `json:"change_id_short"`
	CommitID           string   `json:"commit_id"`
	CommitIDShort      string   `json:"commit_id_short"`
	Parents            []string `json:"parents"`
	Description        string   `json:"description"`
	AuthorName         string   `json:"author_name"`
	AuthorEmail        string   `json:"author_email"`
	AuthorTimestamp    string   `json:"author_timestamp"`
	CommitterTimestamp string   `json:"committer_timestamp"`
	Bookmarks          []string `json:"bookmarks"`
	RemoteBookmarks    []string `json:"remote_bookmarks"`
	Tags               []string `json:"tags"`
	Empty              bool     `json:"empty"`
	Conflict           bool     `json:"conflict"`
	Immutable          bool     `json:"immutable"`
	CurrentWorkingCopy bool     `json:"current_working_copy"`
	WorkingCopies      []string `json:"working_copies"`
	UnresolvedCount    int      `json:"unresolved_count"`
}

// FileSummary describes one changed file as reported by `jj diff --summary`.
// Path is the new path for renames/copies and the only path for other statuses.
type FileSummary struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
	// Status is one of "added", "modified", "deleted", "renamed", "copied".
	Status string `json:"status"`
}

// DiffFile is a single file in a unified git diff.
type DiffFile struct {
	OldPath   string     `json:"old_path"`
	NewPath   string     `json:"new_path"`
	Status    string     `json:"status"` // "added", "modified", "deleted", "renamed", "copied"
	IsBinary  bool       `json:"is_binary"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Hunks     []DiffHunk `json:"hunks"`
}

// DiffHunk is one `@@ ... @@` section of a unified diff.
type DiffHunk struct {
	Header   string     `json:"header"`
	OldStart int        `json:"old_start"`
	OldLines int        `json:"old_lines"`
	NewStart int        `json:"new_start"`
	NewLines int        `json:"new_lines"`
	Lines    []DiffLine `json:"lines"`
}

// DiffLine is one line inside a DiffHunk. OldLine and NewLine are nil when the
// line does not exist on that side of the diff.
type DiffLine struct {
	Type    string `json:"type"` // "context", "add", "delete", "no_newline"
	OldLine *int   `json:"old_line,omitempty"`
	NewLine *int   `json:"new_line,omitempty"`
	Content string `json:"content"`
}
