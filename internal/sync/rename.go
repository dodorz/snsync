package sync

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/dodorz/snsync/internal/store"
)

// Rename is a planned local file rename from one base name to another.
type Rename struct {
	From string
	To   string
}

// PlanLocalRenames computes the names the local note files should have, using
// the same rule as sync: the front matter "title" when present, otherwise the
// first non-empty line of the body. A name that already follows the rule
// (including a " (2)" uniquifier) is left alone, and so is the file's existing
// extension: an existing file keeps being a .md, a .txt or whatever it is.
//
// Extensions are carried over as they are, so a local rename never changes a
// note's format on the server; only renaming a file to .md or .txt by hand
// does that (see format.go).
//
// Names are compared the way the local filesystem compares them, so a file whose
// name only differs in case or Unicode composition is not renamed back and forth
// forever, and two notes whose names would collide there get the " (2)"
// uniquifier.
//
// Existing entries that are not part of the plan stay reserved, so a rename
// never overwrites an unrelated file or directory.
func PlanLocalRenames(dir string) ([]Rename, error) {
	names, err := store.ListNotes(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	sort.Strings(names)
	rules := ProbeNameRules(dir)

	type item struct {
		name  string
		stem  string
		ext   string
		match bool
	}
	items := make([]item, 0, len(names))
	for _, name := range names {
		full, err := store.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		front, body := store.SplitFrontMatter(full)
		title, ok := store.FrontMatterTitle(front)
		if !ok {
			title = Title(body)
		}
		stem := Sanitize(title)
		ext := filepath.Ext(name)
		match := rules.Key(stemOf(name)) == rules.Key(stem) ||
			ResolvesToSameFile(dir, name, stem+ext)
		items = append(items, item{name: name, stem: stem, ext: ext, match: match})
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, e := range entries {
		taken[rules.Key(e.Name())] = true
	}
	// Names that are about to be vacated can be reused by other files, which
	// makes swaps (a<->b) and chains (a->b, b->c) come out right.
	for _, it := range items {
		if !it.match {
			delete(taken, rules.Key(it.name))
		}
	}

	var out []Rename
	for _, it := range items {
		if it.match {
			continue
		}
		name := it.stem + it.ext
		for i := 2; taken[rules.Key(name)]; i++ {
			name = it.stem + " (" + itoa(i) + ")" + it.ext
		}
		taken[rules.Key(name)] = true
		out = append(out, Rename{From: it.name, To: name})
	}
	return out, nil
}

// ApplyLocalRenames performs the planned renames. Sources are moved to
// temporary names first, so swaps and chains do not clobber each other.
func ApplyLocalRenames(dir string, renames []Rename) error {
	if len(renames) == 0 {
		return nil
	}
	tmps := make(map[string]string, len(renames))
	for i, r := range renames {
		tmp := filepath.Join(dir, fmt.Sprintf(".snsync-rename-%d-%s.tmp", i, localHex(4)))
		if err := os.Rename(filepath.Join(dir, r.From), tmp); err != nil {
			for from, t := range tmps {
				_ = os.Rename(t, filepath.Join(dir, from))
			}
			return err
		}
		tmps[r.From] = tmp
	}
	for _, r := range renames {
		if err := os.Rename(tmps[r.From], filepath.Join(dir, r.To)); err != nil {
			return err
		}
	}
	return nil
}
