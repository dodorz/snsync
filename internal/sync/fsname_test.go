package sync

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dodorz/snsync/internal/simperium"
)

// The probe must describe the filesystem it ran on, so the assertion is written
// against what the filesystem does rather than a hard-coded platform.
func TestProbeNameRulesDetectsCaseFolding(t *testing.T) {
	dir := t.TempDir()
	rules := ProbeNameRules(dir)

	if err := os.WriteFile(filepath.Join(dir, "probe.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "PROBE.md"))
	if same := err == nil; same != rules.FoldCase {
		t.Fatalf("probe said FoldCase=%v but the filesystem says %v", rules.FoldCase, same)
	}
}

// The probe creates its temporary file next to the notes and cleans up.
func TestProbeNameRulesLeavesNoFiles(t *testing.T) {
	dir := t.TempDir()
	ProbeNameRules(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("probe left files behind: %v", names)
	}
}

// An unwritable directory falls back to the platform default instead of
// pretending nothing folds.
func TestProbeNameRulesFallsBack(t *testing.T) {
	rules := ProbeNameRules(filepath.Join(t.TempDir(), "does-not-exist"))
	if rules != platformNameRules() {
		t.Fatalf("fallback = %+v, want %+v", rules, platformNameRules())
	}
}

func TestNameRulesKey(t *testing.T) {
	var plain NameRules
	if plain.Key("Notes.md") == plain.Key("notes.md") {
		t.Fatal("without folding, names differing in case must differ")
	}
	if plain.Key("café") != "café" {
		t.Fatal("without folding the key must be the name itself")
	}

	fold := NameRules{FoldCase: true}
	if fold.Key("Notes.md") != fold.Key("notes.md") {
		t.Fatal("FoldCase should make the keys equal")
	}
	if fold.Key("K") != fold.Key("k") {
		t.Fatal("simple folding should treat K and k as equal")
	}
	// Every rune in a folding cycle maps to one value, including the Kelvin
	// sign, and the mapping is idempotent.
	if fold.Key("K") != fold.Key("\u212a") {
		t.Fatal("Kelvin sign should fold with K")
	}
	key := fold.Key("Straße")
	if fold.Key(key) != key {
		t.Fatal("folding is not idempotent")
	}
}

// A tracked file whose name differs from the title only in case must keep its
// name instead of being rewritten on every pass. The rules are forced so the
// case is covered on a case-sensitive host too.
func TestCaseOnlyDifferenceKeepsTheName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Meeting Notes.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	e := &Engine{names: NameRules{FoldCase: true}}
	if !e.nameStemMatches(dir, "Meeting Notes.md", "meeting notes") {
		t.Fatal("a case-only difference was not recognised as the same name")
	}
	// Without folding (a case-sensitive filesystem) the name is different, and
	// since it does not resolve to the same file it is renamed.
	e.names = NameRules{}
	if e.nameStemMatches(dir, "Meeting Notes.md", "meeting notes") {
		t.Fatal("case-sensitive rules should not match a different name")
	}
	// A genuinely different stem is never a match.
	if e.nameStemMatches(dir, "Meeting Notes.md", "other notes") {
		t.Fatal("different stems matched")
	}
}

// Even on a case-sensitive filesystem, a name that resolves to the same file
// (the filesystem normalized it) counts as a match.
func TestNormalizedDifferenceKeepsTheName(t *testing.T) {
	dir := t.TempDir()
	stored := "cafe\u0301.md" // decomposed, as macOS stores it
	if err := os.WriteFile(filepath.Join(dir, stored), []byte("x"), 0o644); err != nil {
		t.Skipf("filesystem rejects decomposed names: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatal("read dir")
	}
	// Whatever the filesystem stored it as, asking for the composed spelling
	// must land on that same file.
	onDisk := entries[0].Name()
	if !ResolvesToSameFile(dir, onDisk, "cafe\u0301.md") {
		t.Fatalf("%q does not resolve to itself", onDisk)
	}
	if onDisk == "caf\u00e9.md" && !ResolvesToSameFile(dir, onDisk, "caf\u00e9.md") {
		t.Fatalf("%q does not resolve to its composed spelling", onDisk)
	}
}

// Two notes whose titles differ only by case must not be given names that are
// the same file on a case-insensitive filesystem.
func TestAssignFilenamesUniquifiesCaseCollisions(t *testing.T) {
	h := newHarness(t)
	// Pretend names are compared case-insensitively, whatever the test host is.
	h.eng.names = NameRules{FoldCase: true}
	h.eng.namesProbed = true
	h.srv.put("a", simperium.Note{Content: "Alpha note", SystemTags: []string{"markdown"}})
	h.srv.put("b", simperium.Note{Content: "alpha note", SystemTags: []string{"markdown"}})
	h.run(t)

	a := h.stateByServerKey("a")
	b := h.stateByServerKey("b")
	if a == nil || b == nil {
		t.Fatal("notes were not pulled")
	}
	folded := NameRules{FoldCase: true}
	if folded.Key(a.Filename) == folded.Key(b.Filename) {
		t.Fatalf("both notes got the same name: %q and %q", a.Filename, b.Filename)
	}
	if !containsString([]string{a.Filename, b.Filename}, "Alpha note.md") {
		t.Fatalf("neither note kept the plain name: %q, %q", a.Filename, b.Filename)
	}
	if !containsString([]string{a.Filename, b.Filename}, "alpha note (2).md") &&
		!containsString([]string{a.Filename, b.Filename}, "Alpha note (2).md") {
		t.Fatalf("the collision was not uniquified: %q, %q", a.Filename, b.Filename)
	}

	// A follow-up pass must be a no-op: names and note count stay put.
	pushes := h.srv.pushes
	h.run(t)
	if h.srv.pushes != pushes {
		t.Fatalf("second pass pushed: %d -> %d", pushes, h.srv.pushes)
	}
	if got := h.stateByServerKey("a").Filename; got != a.Filename {
		t.Fatalf("name changed on the second pass: %q -> %q", a.Filename, got)
	}
	if got := h.stateByServerKey("b").Filename; got != b.Filename {
		t.Fatalf("name changed on the second pass: %q -> %q", b.Filename, got)
	}
}

// When the filesystem says two spellings are the same file, the stored one is
// kept. A hard link stands in for the filesystems that normalize names, so the
// behaviour is covered on hosts that do not.
func TestNameStemMatchesAcceptsSameFile(t *testing.T) {
	dir := t.TempDir()
	// The stored name is the decomposed spelling; the title produces the
	// composed one.
	stored := "cafe\u0301.md"
	if err := os.WriteFile(filepath.Join(dir, stored), []byte("x"), 0o644); err != nil {
		t.Skipf("filesystem rejected the decomposed name: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatal("read dir")
	}
	onDisk := entries[0].Name()
	if err := os.Link(filepath.Join(dir, onDisk), filepath.Join(dir, "caf\u00e9.md")); err != nil {
		t.Skipf("hard links not supported: %v", err)
	}

	e := &Engine{}
	if !e.nameStemMatches(dir, onDisk, "caf\u00e9") {
		t.Fatalf("%q and %q are the same file but were treated as different", onDisk, "caf\u00e9")
	}
	// A name that is genuinely another file is still renamed.
	if err := os.WriteFile(filepath.Join(dir, "other.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if e.nameStemMatches(dir, "other.md", "caf\u00e9") {
		t.Fatal("a different file matched")
	}
}
