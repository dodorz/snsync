package sync

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// maxStemRunes keeps a name readable. maxStemBytes is the real bound: 80
	// CJK or emoji characters are over 240 bytes, and a name may not exceed
	// 255 bytes on the common file systems. 200 leaves room for a long
	// extension and a " (12)" uniquifier.
	maxStemRunes = 80
	maxStemBytes = 200
	// ellipsis marks a name that had to be shortened, so truncation is visible
	// instead of looking like the note's own title.
	ellipsis = "…"
)

var (
	// Control characters cannot appear in a file name and carry no meaning in
	// a title, so they become separators.
	controlRe = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	// A colon swallows the spaces that follow it: the full-width colon already
	// reads as spaced, so "a: b" becomes "a：b" rather than "a： b".
	colonRe = regexp.MustCompile(`:[ \t]*`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// replacements maps the characters that are illegal in a file name on at least
// one supported platform to a look-alike that is legal everywhere. Filtering
// them to a space would mangle a title such as "Re: hello/world"; keeping a
// visible character preserves what the author wrote.
var replacements = strings.NewReplacer(
	"/", "／", // U+FF0F FULLWIDTH SOLIDUS
	`\`, "＼", // U+FF3C FULLWIDTH REVERSE SOLIDUS
	":", "：", // U+FF1A FULLWIDTH COLON (only reached when no space follows)
	"*", "＊", // U+FF0A FULLWIDTH ASTERISK
	"?", "？", // U+FF1F FULLWIDTH QUESTION MARK
	`"`, "＂", // U+FF02 FULLWIDTH QUOTATION MARK
	"<", "＜", // U+FF1C FULLWIDTH LESS-THAN SIGN
	">", "＞", // U+FF1E FULLWIDTH GREATER-THAN SIGN
	"|", "｜", // U+FF5C FULLWIDTH VERTICAL LINE
)

// breakRunes are the characters a shortened name may end at. Cutting there
// keeps whole words and clauses instead of slicing one in half; a space is
// included so Latin titles break between words.
const breakRunes = " ，。、；：！？…—–·,.!?;:）)】」》〉'\"／｜"

// Title derives a note title from its content. Following Simplenote's
// convention the title is the first line, but blank leading lines are skipped
// so that notes starting with an empty line still get a useful name. The title
// is not shortened here: Sanitize does that, at a natural break.
func Title(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		// Strip leading markdown heading markers for a cleaner file name.
		line = strings.TrimLeft(line, "#")
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return "untitled"
}

// Sanitize turns an arbitrary title into a safe file name stem.
//
// Characters that are illegal in a file name are replaced by a full-width
// look-alike instead of being dropped, so "Why? Because: yes/no" keeps its
// meaning as "Why？ Because：yes／no". Only what cannot be represented at all (a
// control character) becomes a separator. A stem that is too long is cut at the
// last word or punctuation break that fits and marked with "…".
func Sanitize(name string) string {
	name = controlRe.ReplaceAllString(name, " ")
	name = colonRe.ReplaceAllString(name, "：")
	name = replacements.Replace(name)
	name = spaceRe.ReplaceAllString(name, " ")
	// Trailing dots and spaces are silently dropped by Windows, which would
	// make the file unopenable there.
	name = strings.Trim(name, " .")
	if name == "" {
		name = "untitled"
	}
	if isReserved(name) {
		name = "_" + name
	}
	return shortenStem(name)
}

// shortenStem bounds a stem to maxStemRunes runes and maxStemBytes bytes,
// cutting at a break rune where possible and appending "…".
//
// It is idempotent: a name it produced is short enough and ends in "…", so
// running it again changes nothing. That matters because the sync compares the
// file name with Sanitize(title) on every pass.
func shortenStem(s string) string {
	if utf8.RuneCountInString(s) <= maxStemRunes && len(s) <= maxStemBytes {
		return s
	}
	// Leave room for the marker itself.
	head := truncateBytes(s, maxStemBytes-len(ellipsis))
	if r := []rune(head); len(r) > maxStemRunes-1 {
		head = string(r[:maxStemRunes-1])
	}
	// Only cut at a break when that still keeps at least half of the name;
	// otherwise the result would be needlessly short.
	if idx := lastBreak(head); idx > len(head)/2 {
		head = head[:idx]
	}
	head = strings.TrimRight(head, " .")
	if head == "" {
		// Nothing but separators: fall back to a hard cut of the original.
		head = strings.TrimRight(truncateBytes(s, maxStemBytes-len(ellipsis)), " .")
		if head == "" {
			return "untitled"
		}
	}
	return head + ellipsis
}

// lastBreak returns the byte offset of the last break rune in s, or 0. The cut
// happens in front of it: the ellipsis replaces the punctuation, so
// "标题，下一句" shortens to "标题…" rather than "标题，…".
func lastBreak(s string) int {
	idx := 0
	for i, r := range s {
		if strings.ContainsRune(breakRunes, r) {
			idx = i
		}
	}
	return idx
}

// isReserved reports whether a stem is a Windows device name. Windows reserves
// these with any extension ("NUL.txt" is still NUL) and also the superscript
// forms COM¹ and LPT², so the comparison uses the part before the first dot.
func isReserved(name string) bool {
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.ToLower(strings.TrimSpace(base))
	switch base {
	case "con", "prn", "aux", "nul", "conin$", "conout$":
		return true
	}
	if !strings.HasPrefix(base, "com") && !strings.HasPrefix(base, "lpt") {
		return false
	}
	switch rest := base[3:]; {
	case len(rest) == 1 && rest[0] >= '0' && rest[0] <= '9':
		return true
	case rest == "¹" || rest == "²" || rest == "³":
		return true
	}
	return false
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// truncateBytes cuts s to at most maxBytes without splitting a rune.
func truncateBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := []byte(s)[:maxBytes]
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
