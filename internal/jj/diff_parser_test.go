package jj

import "testing"

func TestParseUnifiedDiffEmpty(t *testing.T) {
	files := ParseUnifiedDiff("")
	if files == nil {
		t.Fatal("expected non-nil empty slice")
	}
	if len(files) != 0 {
		t.Fatalf("expected 0 files, got %d", len(files))
	}

	if files := ParseUnifiedDiff(" \n\n"); len(files) != 0 {
		t.Fatalf("expected 0 files for whitespace input, got %d", len(files))
	}
}

func TestParseUnifiedDiffAddedFile(t *testing.T) {
	raw := `diff --git a/new.txt b/new.txt
new file mode 100644
index 0000000..e69de29
--- /dev/null
+++ b/new.txt
@@ -0,0 +1,2 @@
+hello
+world
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Status != "added" {
		t.Errorf("status = %q, want added", f.Status)
	}
	if f.OldPath != "" {
		t.Errorf("old path = %q, want empty", f.OldPath)
	}
	if f.NewPath != "new.txt" {
		t.Errorf("new path = %q, want new.txt", f.NewPath)
	}
	if f.IsBinary {
		t.Error("file should not be binary")
	}
	if f.Additions != 2 || f.Deletions != 0 {
		t.Errorf("counts = +%d/-%d, want +2/-0", f.Additions, f.Deletions)
	}
	if len(f.Hunks) != 1 {
		t.Fatalf("expected 1 hunk, got %d", len(f.Hunks))
	}
	h := f.Hunks[0]
	if h.OldStart != 0 || h.OldLines != 0 || h.NewStart != 1 || h.NewLines != 2 {
		t.Errorf("hunk range = -%d,%d +%d,%d, want -0,0 +1,2", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
	}
	if len(h.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(h.Lines))
	}
	for i, want := range []string{"hello", "world"} {
		line := h.Lines[i]
		if line.Type != "add" {
			t.Errorf("line %d type = %q, want add", i, line.Type)
		}
		if line.OldLine != nil {
			t.Errorf("line %d old line = %v, want nil", i, *line.OldLine)
		}
		if line.NewLine == nil || *line.NewLine != i+1 {
			t.Errorf("line %d new line = %v, want %d", i, line.NewLine, i+1)
		}
		if line.Content != want {
			t.Errorf("line %d content = %q, want %q", i, line.Content, want)
		}
	}
}

func TestParseUnifiedDiffModifiedFile(t *testing.T) {
	raw := `diff --git a/a.txt b/a.txt
index 1111111..2222222 100644
--- a/a.txt
+++ b/a.txt
@@ -1,3 +1,4 @@
 one
-two
+TWO
+three
 four
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Status != "modified" {
		t.Errorf("status = %q, want modified", f.Status)
	}
	if f.OldPath != "a.txt" || f.NewPath != "a.txt" {
		t.Errorf("paths = %q -> %q, want a.txt -> a.txt", f.OldPath, f.NewPath)
	}
	if f.Additions != 2 || f.Deletions != 1 {
		t.Errorf("counts = +%d/-%d, want +2/-1", f.Additions, f.Deletions)
	}
	h := f.Hunks[0]
	if h.OldStart != 1 || h.OldLines != 3 || h.NewStart != 1 || h.NewLines != 4 {
		t.Errorf("hunk range = -%d,%d +%d,%d, want -1,3 +1,4", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
	}

	type wantLine struct {
		typ     string
		oldLine *int
		newLine *int
		content string
	}
	one, two, three, four := 1, 2, 3, 4
	want := []wantLine{
		{"context", &one, &one, "one"},
		{"delete", &two, nil, "two"},
		{"add", nil, &two, "TWO"},
		{"add", nil, &three, "three"},
		{"context", &three, &four, "four"},
	}
	if len(h.Lines) != len(want) {
		t.Fatalf("expected %d lines, got %d", len(want), len(h.Lines))
	}
	for i, w := range want {
		got := h.Lines[i]
		if got.Type != w.typ || got.Content != w.content {
			t.Errorf("line %d = %s %q, want %s %q", i, got.Type, got.Content, w.typ, w.content)
		}
		if !intPtrEqual(got.OldLine, w.oldLine) {
			t.Errorf("line %d old line = %v, want %v", i, got.OldLine, w.oldLine)
		}
		if !intPtrEqual(got.NewLine, w.newLine) {
			t.Errorf("line %d new line = %v, want %v", i, got.NewLine, w.newLine)
		}
	}
}

func TestParseUnifiedDiffDeletedFile(t *testing.T) {
	raw := `diff --git a/old.txt b/old.txt
deleted file mode 100644
index 1111111..0000000
--- a/old.txt
+++ /dev/null
@@ -1,1 +0,0 @@
-bye
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Status != "deleted" {
		t.Errorf("status = %q, want deleted", f.Status)
	}
	if f.OldPath != "old.txt" || f.NewPath != "" {
		t.Errorf("paths = %q -> %q, want old.txt -> empty", f.OldPath, f.NewPath)
	}
	if f.Additions != 0 || f.Deletions != 1 {
		t.Errorf("counts = +%d/-%d, want +0/-1", f.Additions, f.Deletions)
	}
	line := f.Hunks[0].Lines[0]
	if line.Type != "delete" || line.OldLine == nil || *line.OldLine != 1 || line.NewLine != nil {
		t.Errorf("unexpected delete line: %+v", line)
	}
}

func TestParseUnifiedDiffRenamedFile(t *testing.T) {
	raw := `diff --git a/old.txt b/new.txt
similarity index 100%
rename from old.txt
rename to new.txt
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Status != "renamed" {
		t.Errorf("status = %q, want renamed", f.Status)
	}
	if f.OldPath != "old.txt" || f.NewPath != "new.txt" {
		t.Errorf("paths = %q -> %q, want old.txt -> new.txt", f.OldPath, f.NewPath)
	}
	if len(f.Hunks) != 0 {
		t.Errorf("expected no hunks, got %d", len(f.Hunks))
	}
}

func TestParseUnifiedDiffCopiedFile(t *testing.T) {
	raw := `diff --git a/src.txt b/copy.txt
similarity index 100%
copy from src.txt
copy to copy.txt
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Status != "copied" {
		t.Errorf("status = %q, want copied", f.Status)
	}
	if f.OldPath != "src.txt" || f.NewPath != "copy.txt" {
		t.Errorf("paths = %q -> %q, want src.txt -> copy.txt", f.OldPath, f.NewPath)
	}
}

func TestParseUnifiedDiffBinaryFiles(t *testing.T) {
	raw := `diff --git a/image.png b/image.png
new file mode 100644
index 0000000..1111111
Binary files /dev/null and b/image.png differ
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if !f.IsBinary {
		t.Error("expected binary file")
	}
	if f.Status != "added" {
		t.Errorf("status = %q, want added", f.Status)
	}
	if f.NewPath != "image.png" {
		t.Errorf("new path = %q, want image.png", f.NewPath)
	}
	if len(f.Hunks) != 0 {
		t.Errorf("expected no hunks, got %d", len(f.Hunks))
	}
}

func TestParseUnifiedDiffGITBinaryPatch(t *testing.T) {
	raw := `diff --git a/data.bin b/data.bin
index 1111111..2222222 100644
GIT binary patch
literal 4
LcmZQzU|?Vb

literal 0
HcmV?d00001

diff --git a/after.txt b/after.txt
--- a/after.txt
+++ b/after.txt
@@ -1 +1 @@
-old
+new
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(files))
	}
	if !files[0].IsBinary {
		t.Error("first file should be binary")
	}
	if files[0].Status != "modified" {
		t.Errorf("first file status = %q, want modified", files[0].Status)
	}
	if files[1].IsBinary {
		t.Error("second file should not be binary")
	}
	if files[1].NewPath != "after.txt" || files[1].Additions != 1 || files[1].Deletions != 1 {
		t.Errorf("unexpected second file: %+v", files[1])
	}
}

func TestParseUnifiedDiffQuotedPaths(t *testing.T) {
	raw := `diff --git "a/my file.txt" "b/my file.txt"
index 1111111..2222222 100644
--- "a/my file.txt"
+++ "b/my file.txt"
@@ -1 +1 @@
-old
+new
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.OldPath != "my file.txt" || f.NewPath != "my file.txt" {
		t.Errorf("paths = %q -> %q, want my file.txt -> my file.txt", f.OldPath, f.NewPath)
	}
	h := f.Hunks[0]
	if h.OldStart != 1 || h.OldLines != 1 || h.NewStart != 1 || h.NewLines != 1 {
		t.Errorf("single-line hunk range = -%d,%d +%d,%d, want -1,1 +1,1", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
	}
}

func TestParseUnifiedDiffQuotedEscape(t *testing.T) {
	raw := `diff --git "a/tab\tname.txt" "b/tab\tname.txt"
new file mode 100644
--- /dev/null
+++ "b/tab\tname.txt"
@@ -0,0 +1 @@
+content
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	if want := "tab\tname.txt"; files[0].NewPath != want {
		t.Errorf("new path = %q, want %q", files[0].NewPath, want)
	}
}

func TestParseUnifiedDiffUnquotedPathWithSpaces(t *testing.T) {
	raw := `diff --git a/my file.txt b/my file.txt
--- a/my file.txt
+++ b/my file.txt
@@ -1 +1 @@
-old
+new
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.OldPath != "my file.txt" || f.NewPath != "my file.txt" {
		t.Errorf("paths = %q -> %q, want my file.txt -> my file.txt", f.OldPath, f.NewPath)
	}
}

func TestParseUnifiedDiffNoNewlineAtEOF(t *testing.T) {
	raw := `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1,2 +1,2 @@
 line1
-old
\ No newline at end of file
+new
\ No newline at end of file
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.Additions != 1 || f.Deletions != 1 {
		t.Errorf("counts = +%d/-%d, want +1/-1", f.Additions, f.Deletions)
	}
	h := f.Hunks[0]
	if len(h.Lines) != 5 {
		t.Fatalf("expected 5 lines, got %d: %+v", len(h.Lines), h.Lines)
	}
	wantTypes := []string{"context", "delete", "no_newline", "add", "no_newline"}
	for i, want := range wantTypes {
		if h.Lines[i].Type != want {
			t.Errorf("line %d type = %q, want %q", i, h.Lines[i].Type, want)
		}
	}
	for i, line := range h.Lines {
		if line.Type == "no_newline" {
			if line.OldLine != nil || line.NewLine != nil {
				t.Errorf("no_newline line %d should not have line numbers: %+v", i, line)
			}
			if line.Content != "No newline at end of file" {
				t.Errorf("no_newline line %d content = %q", i, line.Content)
			}
		}
	}
	// The markers must not advance the counters: the final add is new line 2.
	if h.Lines[3].NewLine == nil || *h.Lines[3].NewLine != 2 {
		t.Errorf("add line number = %v, want 2", h.Lines[3].NewLine)
	}
}

func TestParseUnifiedDiffMultipleFiles(t *testing.T) {
	raw := `diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -1 +1 @@
-a
+b
diff --git a/b.txt b/b.txt
deleted file mode 100644
--- a/b.txt
+++ /dev/null
@@ -1 +0,0 @@
-b
`
	files := ParseUnifiedDiff(raw)
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(files))
	}
	if files[0].Status != "modified" || files[1].Status != "deleted" {
		t.Errorf("statuses = %q, %q; want modified, deleted", files[0].Status, files[1].Status)
	}
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
