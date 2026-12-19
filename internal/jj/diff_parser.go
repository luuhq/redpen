package jj

import (
	"regexp"
	"strconv"
	"strings"
)

var hunkHeaderRE = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@(?: (.*))?$`)

// ParseUnifiedDiff parses the output of `jj diff --git` (or `git diff`) into
// structured files, hunks and lines. An empty input yields an empty, non-nil
// slice.
func ParseUnifiedDiff(raw string) []DiffFile {
	p := &diffParser{files: make([]DiffFile, 0)}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		p.parseLine(line)
	}
	p.flush()
	return p.files
}

type diffParser struct {
	files []DiffFile
	cur   *DiffFile
	hunk  *DiffHunk

	oldLine int
	newLine int

	oldPath string
	newPath string

	oldIsDevNull bool
	newIsDevNull bool

	sawNewFile     bool
	sawDeletedFile bool
	renameFrom     string
	renameTo       string
	copyFrom       string
	copyTo         string

	inBinaryPatch bool
}

func (p *diffParser) parseLine(line string) {
	if strings.HasPrefix(line, "diff --git ") {
		p.flush()
		p.inBinaryPatch = false
		oldPath, newPath, ok := splitDiffHeaderPaths(strings.TrimPrefix(line, "diff --git "))
		if !ok {
			oldPath, newPath = "", ""
		}
		p.oldPath = stripDiffPathPrefix(oldPath, "a")
		p.newPath = stripDiffPathPrefix(newPath, "b")
		p.cur = &DiffFile{
			OldPath: p.oldPath,
			NewPath: p.newPath,
			Status:  "modified",
			Hunks:   make([]DiffHunk, 0),
		}
		return
	}

	if p.inBinaryPatch {
		return
	}

	if strings.HasPrefix(line, "Binary files ") && strings.HasSuffix(line, " differ") {
		if p.cur == nil {
			p.cur = &DiffFile{Status: "modified", Hunks: make([]DiffHunk, 0)}
		}
		p.cur.IsBinary = true
		body := strings.TrimSuffix(strings.TrimPrefix(line, "Binary files "), " differ")
		if idx := strings.LastIndex(body, " and "); idx >= 0 {
			oldPath := unquoteGitPath(body[:idx])
			newPath := unquoteGitPath(body[idx+len(" and "):])
			p.setOldPath(oldPath)
			p.setNewPath(newPath)
		}
		return
	}

	if line == "GIT binary patch" {
		if p.cur == nil {
			p.cur = &DiffFile{Status: "modified", Hunks: make([]DiffHunk, 0)}
		}
		p.cur.IsBinary = true
		p.inBinaryPatch = true
		return
	}

	// File metadata only appears before the first hunk of a file. Guarding on
	// hunk == nil avoids mistaking deleted/added content lines such as
	// "--- foo" or "+++ bar" for file headers.
	if p.hunk == nil {
		switch {
		case strings.HasPrefix(line, "new file mode "):
			p.sawNewFile = true
			return
		case strings.HasPrefix(line, "deleted file mode "):
			p.sawDeletedFile = true
			return
		case strings.HasPrefix(line, "rename from "):
			p.renameFrom = unquoteGitPath(strings.TrimPrefix(line, "rename from "))
			return
		case strings.HasPrefix(line, "rename to "):
			p.renameTo = unquoteGitPath(strings.TrimPrefix(line, "rename to "))
			return
		case strings.HasPrefix(line, "copy from "):
			p.copyFrom = unquoteGitPath(strings.TrimPrefix(line, "copy from "))
			return
		case strings.HasPrefix(line, "copy to "):
			p.copyTo = unquoteGitPath(strings.TrimPrefix(line, "copy to "))
			return
		case strings.HasPrefix(line, "--- "):
			if p.cur == nil {
				p.cur = &DiffFile{Status: "modified", Hunks: make([]DiffHunk, 0)}
			}
			p.setOldPath(unquoteGitPath(strings.TrimPrefix(line, "--- ")))
			return
		case strings.HasPrefix(line, "+++ "):
			if p.cur == nil {
				p.cur = &DiffFile{Status: "modified", Hunks: make([]DiffHunk, 0)}
			}
			p.setNewPath(unquoteGitPath(strings.TrimPrefix(line, "+++ ")))
			return
		}
	}

	if strings.HasPrefix(line, "@@ ") {
		m := hunkHeaderRE.FindStringSubmatch(line)
		if m == nil {
			return
		}
		if p.cur == nil {
			p.cur = &DiffFile{Status: "modified", Hunks: make([]DiffHunk, 0)}
		}
		if p.hunk != nil {
			p.cur.Hunks = append(p.cur.Hunks, *p.hunk)
		}
		oldStart, _ := strconv.Atoi(m[1])
		oldLines := 1
		if m[2] != "" {
			oldLines, _ = strconv.Atoi(m[2])
		}
		newStart, _ := strconv.Atoi(m[3])
		newLines := 1
		if m[4] != "" {
			newLines, _ = strconv.Atoi(m[4])
		}
		p.hunk = &DiffHunk{
			Header:   line,
			OldStart: oldStart,
			OldLines: oldLines,
			NewStart: newStart,
			NewLines: newLines,
			Lines:    make([]DiffLine, 0),
		}
		p.oldLine = oldStart
		p.newLine = newStart
		return
	}

	if p.hunk == nil || p.cur == nil {
		return
	}

	switch {
	case strings.HasPrefix(line, "+"):
		lineNo := p.newLine
		p.hunk.Lines = append(p.hunk.Lines, DiffLine{
			Type:    "add",
			NewLine: &lineNo,
			Content: line[1:],
		})
		p.cur.Additions++
		p.newLine++
	case strings.HasPrefix(line, "-"):
		lineNo := p.oldLine
		p.hunk.Lines = append(p.hunk.Lines, DiffLine{
			Type:    "delete",
			OldLine: &lineNo,
			Content: line[1:],
		})
		p.cur.Deletions++
		p.oldLine++
	case strings.HasPrefix(line, "\\"):
		p.hunk.Lines = append(p.hunk.Lines, DiffLine{
			Type:    "no_newline",
			Content: strings.TrimSpace(line[1:]),
		})
	case strings.HasPrefix(line, " "):
		oldNo := p.oldLine
		newNo := p.newLine
		p.hunk.Lines = append(p.hunk.Lines, DiffLine{
			Type:    "context",
			OldLine: &oldNo,
			NewLine: &newNo,
			Content: line[1:],
		})
		p.oldLine++
		p.newLine++
	case line == "":
		// Trailing newline at the end of the diff (or a blank separator).
		return
	}
}

func (p *diffParser) setOldPath(path string) {
	if path == "/dev/null" {
		p.oldIsDevNull = true
		p.oldPath = ""
		return
	}
	p.oldIsDevNull = false
	p.oldPath = stripDiffPathPrefix(path, "a")
}

func (p *diffParser) setNewPath(path string) {
	if path == "/dev/null" {
		p.newIsDevNull = true
		p.newPath = ""
		return
	}
	p.newIsDevNull = false
	p.newPath = stripDiffPathPrefix(path, "b")
}

func (p *diffParser) flush() {
	if p.hunk != nil && p.cur != nil {
		p.cur.Hunks = append(p.cur.Hunks, *p.hunk)
		p.hunk = nil
	}
	if p.cur == nil {
		return
	}

	if p.renameFrom != "" {
		p.oldPath = p.renameFrom
	}
	if p.renameTo != "" {
		p.newPath = p.renameTo
	}
	if p.copyFrom != "" {
		p.oldPath = p.copyFrom
	}
	if p.copyTo != "" {
		p.newPath = p.copyTo
	}

	status := "modified"
	switch {
	case p.sawNewFile || (p.oldIsDevNull && !p.newIsDevNull):
		status = "added"
	case p.sawDeletedFile || (p.newIsDevNull && !p.oldIsDevNull):
		status = "deleted"
	case p.renameFrom != "" || p.renameTo != "":
		status = "renamed"
	case p.copyFrom != "" || p.copyTo != "":
		status = "copied"
	}

	switch status {
	case "added":
		p.oldPath = ""
	case "deleted":
		p.newPath = ""
	}

	p.cur.OldPath = p.oldPath
	p.cur.NewPath = p.newPath
	p.cur.Status = status
	if p.cur.Hunks == nil {
		p.cur.Hunks = make([]DiffHunk, 0)
	}
	p.files = append(p.files, *p.cur)

	p.cur = nil
	p.oldPath = ""
	p.newPath = ""
	p.oldIsDevNull = false
	p.newIsDevNull = false
	p.sawNewFile = false
	p.sawDeletedFile = false
	p.renameFrom = ""
	p.renameTo = ""
	p.copyFrom = ""
	p.copyTo = ""
}

// stripDiffPathPrefix removes a leading "a/" or "b/" (or the given prefix)
// that git adds to paths in diff headers.
func stripDiffPathPrefix(path, prefix string) string {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, prefix+"/") {
		return path[len(prefix)+1:]
	}
	return path
}

// unquoteGitPath decodes a path that git has wrapped in double quotes using
// C-style escapes. Unquoted paths are returned unchanged.
func unquoteGitPath(path string) string {
	path = strings.TrimSpace(path)
	if len(path) < 2 || path[0] != '"' || path[len(path)-1] != '"' {
		return path
	}
	unquoted, err := strconv.Unquote(path)
	if err != nil {
		return path[1 : len(path)-1]
	}
	return unquoted
}

// splitDiffHeaderPaths splits the "a/... b/..." portion of a `diff --git`
// line. It supports quoted paths as well as unquoted paths containing spaces.
func splitDiffHeaderPaths(rest string) (string, string, bool) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", false
	}

	if rest[0] == '"' {
		first, remainder, ok := scanQuotedToken(rest)
		if !ok {
			return "", "", false
		}
		remainder = strings.TrimSpace(remainder)
		if remainder == "" {
			return "", "", false
		}
		if remainder[0] == '"' {
			second, _, ok := scanQuotedToken(remainder)
			if !ok {
				return "", "", false
			}
			return unquoteGitPath(first), unquoteGitPath(second), true
		}
		return unquoteGitPath(first), unquoteGitPath(remainder), true
	}

	if idx := strings.Index(rest, ` "b/`); idx >= 0 {
		second, _, ok := scanQuotedToken(rest[idx+1:])
		if !ok {
			return "", "", false
		}
		return unquoteGitPath(rest[:idx]), unquoteGitPath(second), true
	}
	if idx := strings.Index(rest, " b/"); idx >= 0 {
		return unquoteGitPath(rest[:idx]), unquoteGitPath(rest[idx+1:]), true
	}

	fields := strings.Fields(rest)
	if len(fields) >= 2 {
		return unquoteGitPath(fields[0]), unquoteGitPath(fields[len(fields)-1]), true
	}
	return "", "", false
}

// scanQuotedToken reads a double-quoted token from the start of s and returns
// the token (including quotes) plus the remaining input.
func scanQuotedToken(s string) (token, rest string, ok bool) {
	if s == "" || s[0] != '"' {
		return "", s, false
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		switch {
		case escaped:
			escaped = false
		case s[i] == '\\':
			escaped = true
		case s[i] == '"':
			return s[:i+1], s[i+1:], true
		}
	}
	return "", s, false
}
