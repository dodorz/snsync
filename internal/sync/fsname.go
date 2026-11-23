package sync

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

// File names are not the same thing on every filesystem. Two spellings that
// differ only in case, or only in how a character is composed (é as U+00E9 vs
// "e" + U+0301), name one file on macOS and Windows but two on Linux. The sync
// has to know which world it is in:
//
//   - a name the filesystem rewrites (macOS stores names decomposed) must be
//     kept as it is, or the file would be "renamed" on every single pass;
//   - two notes whose names would be the same file must not be given those
//     names, or one would overwrite the other.
//
// Normalization and every other filesystem quirk are handled by asking the
// filesystem itself (Exists / SameFile), so no Unicode tables are needed. Case
// is the exception: a case-insensitive comparison is needed for names that do
// not exist yet, and that only requires the standard library's case folding.

// NameRules describes how the local filesystem compares file names.
type NameRules struct {
	// FoldCase is set when "Notes.md" and "notes.md" are the same file.
	FoldCase bool
}

// Key returns a comparison key: two names with the same key are one file on
// this filesystem.
func (r NameRules) Key(name string) string {
	if !r.FoldCase {
		return name
	}
	var b strings.Builder
	b.Grow(len(name))
	for _, c := range name {
		b.WriteRune(foldRune(c))
	}
	return b.String()
}

// foldRune returns the smallest rune in c's case-folding cycle, so every member
// of the cycle (K, k and the Kelvin sign) maps to the same rune. This is a
// caseless comparison without the locale-specific behaviour of strings.ToLower.
func foldRune(c rune) rune {
	min := c
	for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
		if f < min {
			min = f
		}
	}
	return min
}

// ProbeNameRules works out how the filesystem holding dir compares names, by
// creating a temporary hidden file and looking for its upper-case spelling.
// When the directory cannot be written to, the platform default is assumed.
func ProbeNameRules(dir string) NameRules {
	f, err := os.CreateTemp(dir, ".snsync-probe-a*")
	if err != nil {
		return platformNameRules()
	}
	name := f.Name()
	_ = f.Close()
	defer os.Remove(name)

	base := filepath.Base(name)
	if upper := strings.ToUpper(base); upper != base {
		if _, err := os.Stat(filepath.Join(dir, upper)); err == nil {
			return NameRules{FoldCase: true}
		}
	}
	return NameRules{}
}

func platformNameRules() NameRules {
	switch runtime.GOOS {
	case "windows", "darwin", "ios":
		return NameRules{FoldCase: true}
	}
	return NameRules{}
}

// Exists reports whether name is already present in dir, using the
// filesystem's own comparison. This is what catches a stored name that differs
// from the requested one only in its Unicode composition.
func Exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// ResolvesToSameFile reports whether the two names inside dir refer to the same
// file. It is the final check before a file is renamed: a name that already
// resolves to the target must be left alone.
func ResolvesToSameFile(dir, a, b string) bool {
	if a == b {
		return true
	}
	ia, err := os.Stat(filepath.Join(dir, a))
	if err != nil {
		return false
	}
	ib, err := os.Stat(filepath.Join(dir, b))
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}
