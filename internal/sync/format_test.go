package sync

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dodorz/snsync/internal/simperium"
	"github.com/dodorz/snsync/internal/store"
)

func TestFormatOfExt(t *testing.T) {
	cases := []struct {
		ext  string
		want string
	}{
		{".md", formatMarkdown},
		{".MD", formatMarkdown},
		{".Markdown", formatMarkdown},
		{".txt", formatText},
		{".TXT", formatText},
		{"", ""},
		{".org", formatOther},
		{".markdownx", formatOther},
	}
	for _, c := range cases {
		if got := formatOfExt(c.ext); got != c.want {
			t.Errorf("formatOfExt(%q) = %q, want %q", c.ext, got, c.want)
		}
	}
}

func TestSetFormatKeepsOtherTags(t *testing.T) {
	cases := []struct {
		in     []string
		format string
		want   []string
	}{
		{nil, formatMarkdown, []string{"markdown"}},
		{nil, formatText, nil},
		{[]string{"markdown"}, formatMarkdown, []string{"markdown"}},
		{[]string{"markdown"}, formatText, nil},
		{[]string{"pinned"}, formatMarkdown, []string{"pinned", "markdown"}},
		{[]string{"pinned", "markdown"}, formatText, []string{"pinned"}},
		{[]string{"pinned"}, formatOther, []string{"pinned"}},
	}
	for _, c := range cases {
		got := setFormat(c.in, c.format)
		if len(got) != len(c.want) {
			t.Fatalf("setFormat(%v, %q) = %v, want %v", c.in, c.format, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("setFormat(%v, %q) = %v, want %v", c.in, c.format, got, c.want)
			}
		}
	}
}

// A new markdown file is declared as markdown on the server: the extension is
// the only thing the upload can read.
func TestNewMarkdownFilePushesMarkdownTag(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.md", "hello")
	h.run(t)

	id, n := h.noteByContent("hello")
	if id == "" {
		t.Fatal("note was not pushed")
	}
	if !containsString(n.SystemTags, "markdown") {
		t.Fatalf("markdown file pushed without the markdown tag: %v", n.SystemTags)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "hello.md")); err != nil {
		t.Fatalf("markdown file was not kept as .md: %v", err)
	}
}

// A new plain text file leaves the markdown tag off and stays .txt.
func TestNewTextFilePushesTextNote(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.txt", "hello")
	h.run(t)

	id, n := h.noteByContent("hello")
	if id == "" {
		t.Fatal("note was not pushed")
	}
	if containsString(n.SystemTags, "markdown") {
		t.Fatalf("text file pushed with the markdown tag: %v", n.SystemTags)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "hello.txt")); err != nil {
		t.Fatalf("text file was not kept as .txt: %v", err)
	}
}

// Renaming a file to another recognised extension changes the note's format,
// and the server's tag follows. A rename that keeps the extension changes
// nothing.
func TestLocalRenameChangesServerFormat(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.txt", "hello")
	h.run(t)

	st := h.stateByServerKey(h.mustNoteID(t, "hello.txt"))
	// Same extension, new name: the format is untouched.
	if err := os.Rename(filepath.Join(h.dir, st.Filename), filepath.Join(h.dir, "other.txt")); err != nil {
		t.Fatal(err)
	}
	h.run(t)
	if _, n := h.noteByContent("hello"); containsString(n.SystemTags, "markdown") {
		t.Fatalf("a rename that kept .txt switched the note to markdown: %v", n.SystemTags)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "hello.txt")); err != nil {
		t.Fatalf("note was not named from its body again: %v", err)
	}

	// A new extension is a format change.
	if err := os.Rename(filepath.Join(h.dir, "hello.txt"), filepath.Join(h.dir, "hello.md")); err != nil {
		t.Fatal(err)
	}
	h.run(t)
	if _, n := h.noteByContent("hello"); !containsString(n.SystemTags, "markdown") {
		t.Fatalf("renaming to .md did not mark the note as markdown: %v", n.SystemTags)
	}

	// And back again.
	if err := os.Rename(filepath.Join(h.dir, "hello.md"), filepath.Join(h.dir, "hello.txt")); err != nil {
		t.Fatal(err)
	}
	h.run(t)
	if _, n := h.noteByContent("hello"); containsString(n.SystemTags, "markdown") {
		t.Fatalf("renaming back to .txt did not clear the markdown tag: %v", n.SystemTags)
	}
}

func (h *harness) mustNoteID(t *testing.T, name string) string {
	t.Helper()
	id := h.noteID(t, name)
	if id == "" {
		t.Fatalf("%s carries no note id", name)
	}
	return id
}

// The extension of a file the user renamed decides the format even when the
// note is edited in the same step.
func TestRenameWithEditChangesFormat(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.txt", "hello")
	h.run(t)

	st := h.stateByServerKey(h.mustNoteID(t, "hello.txt"))
	body := h.keepFrontMatter(t, st.Filename, "hello edited")
	if err := os.Rename(filepath.Join(h.dir, st.Filename), filepath.Join(h.dir, "changed.md")); err != nil {
		t.Fatal(err)
	}
	h.write(t, "changed.md", body)
	h.run(t)

	id, n := h.noteByContent("hello edited")
	if id == "" {
		t.Fatal("edited note was not pushed")
	}
	if !containsString(n.SystemTags, "markdown") {
		t.Fatalf("rename to .md with an edit did not switch the format: %v", n.SystemTags)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "hello edited.md")); err != nil {
		t.Fatalf("file was not named .md: %v", err)
	}
}

// A legacy file whose extension and server tag disagree is not converted: the
// sync leaves the pair as it found it.
func TestLegacyFormatMismatchIsLeftAlone(t *testing.T) {
	h := newHarness(t)
	const body = "legacy note"
	h.srv.put("a", simperium.Note{Content: body, SystemTags: []string{"markdown"}})
	h.st.Notes["a"] = &store.NoteState{
		ID:         "a",
		ServerKey:  "a",
		Filename:   "legacy note.txt", // disagrees with the markdown tag
		BaseHash:   store.HashContent(body),
		SystemTags: []string{"markdown"},
	}
	h.write(t, "legacy note.txt", body)

	h.run(t)
	if _, err := os.Stat(filepath.Join(h.dir, "legacy note.txt")); err != nil {
		t.Fatalf("a legacy .txt file with a markdown tag was renamed: %v", err)
	}
	if h.srv.pushes != 0 {
		t.Fatalf("a legacy mismatch caused a push: %d", h.srv.pushes)
	}
	if n := h.srv.notes["a"]; !containsString(n.SystemTags, "markdown") {
		t.Fatalf("the legacy tag was changed: %v", n.SystemTags)
	}

	// Editing the file's content leaves the disagreement alone as well.
	h.write(t, "legacy note.txt", "legacy note edited")
	h.run(t)
	if _, err := os.Stat(filepath.Join(h.dir, "legacy note edited.txt")); err != nil {
		t.Fatalf("an edit renamed the legacy file to another extension: %v", err)
	}
	if n := h.srv.notes["a"]; !containsString(n.SystemTags, "markdown") {
		t.Fatalf("an edit dropped the legacy markdown tag: %v", n.SystemTags)
	}
}

// Repeated passes must not keep renaming: after a format change the note and
// its fetch settle on one name and one tag.
func TestFormatChangeIsIdempotent(t *testing.T) {
	h := newHarness(t)
	h.srv.put("a", simperium.Note{Content: "body", SystemTags: []string{"markdown"}})
	h.run(t)

	h.srv.put("a", simperium.Note{Content: "body"})
	h.run(t)
	if _, err := os.Stat(filepath.Join(h.dir, "body.txt")); err != nil {
		t.Fatalf("not renamed to .txt: %v", err)
	}
	pushes, notes := h.srv.pushes, len(h.srv.notes)
	h.run(t)
	if h.srv.pushes != pushes {
		t.Fatalf("follow-up pass pushed: %d -> %d", pushes, h.srv.pushes)
	}
	if got := len(h.srv.notes); got != notes {
		t.Fatalf("follow-up pass changed the note count: %d -> %d", notes, got)
	}
	files, _ := store.ListNotes(h.dir)
	if len(files) != 1 || files[0] != "body.txt" {
		t.Fatalf("follow-up pass changed the files: %v", files)
	}
}

// The title in the front matter names the file; the format still follows the
// extension, so editing the title alone leaves the extension alone.
func TestTitleRenameKeepsExtension(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.md", "hello")
	h.run(t)

	st := h.stateByServerKey(h.mustNoteID(t, "hello.md"))
	h.write(t, st.Filename, "---\ntitle: Better name\n---\nhello")
	h.run(t)

	if _, err := os.Stat(filepath.Join(h.dir, "Better name.md")); err != nil {
		t.Fatalf("title rename did not keep .md: %v", err)
	}
	if _, n := h.noteByContent("hello"); !containsString(n.SystemTags, "markdown") {
		t.Fatalf("title rename cleared the markdown tag: %v", n.SystemTags)
	}
}

// When the file was renamed to another format and the server dropped its
// markdown tag in the same step, the note settles on the rename's format and
// the server learns it, so the next pass is a no-op.
func TestBothSidesChangeFormatAtOnce(t *testing.T) {
	h := newHarness(t)
	h.write(t, "note.txt", "hello")
	h.run(t)

	st := h.stateByServerKey(h.mustNoteID(t, "hello.txt"))
	if err := os.Rename(filepath.Join(h.dir, st.Filename), filepath.Join(h.dir, "hello.md")); err != nil {
		t.Fatal(err)
	}
	// Same body, no markdown tag: only the metadata and the format differ.
	h.srv.put(st.ServerKey, simperium.Note{Content: "hello"})
	h.run(t)

	if _, n := h.noteByContent("hello"); !containsString(n.SystemTags, "markdown") {
		t.Fatalf("the server tag did not follow the rename: %v", n.SystemTags)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "hello.md")); err != nil {
		t.Fatalf("the renamed file was converted back: %v", err)
	}

	// The next pass has nothing left to do.
	pushes := h.srv.pushes
	h.run(t)
	if h.srv.pushes != pushes {
		t.Fatalf("follow-up pass pushed: %d -> %d", pushes, h.srv.pushes)
	}
}

// An extension the sync does not interpret says nothing about the format, so
// it is neither converted nor used to change the server's tag.
func TestUnusualExtensionDoesNotChangeFormat(t *testing.T) {
	h := newHarness(t)
	h.srv.put("a", simperium.Note{Content: "body", SystemTags: []string{"markdown"}})
	h.run(t)

	name := h.stateByServerKey("a").Filename
	if err := os.Rename(filepath.Join(h.dir, name), filepath.Join(h.dir, "body.org")); err != nil {
		t.Fatal(err)
	}
	h.run(t)

	if _, err := os.Stat(filepath.Join(h.dir, "body.org")); err != nil {
		t.Fatalf("the unusual extension was converted: %v", err)
	}
	if n := h.srv.notes["a"]; !containsString(n.SystemTags, "markdown") {
		t.Fatalf("the unusual extension cleared the markdown tag: %v", n.SystemTags)
	}
}
