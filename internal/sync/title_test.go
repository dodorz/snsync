package sync

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeReplacesIllegalCharacters(t *testing.T) {
	cases := []struct{ in, want string }{
		// The characters that are illegal on at least one supported platform
		// are replaced by a full-width look-alike, not dropped.
		{"a/b", "a／b"},
		{`a\b`, "a＼b"},
		{"a*b", "a＊b"},
		{"a?b", "a？b"},
		{`a"b`, "a＂b"},
		{"a<b", "a＜b"},
		{"a>b", "a＞b"},
		{"a|b", "a｜b"},
		{"a:b", "a：b"},
		// A colon takes the spaces after it with it, so "Re: hello" does not
		// gain a stray space.
		{"Re: hello", "Re：hello"},
		{"Re:\thello", "Re：hello"},
		{"Re:  hello", "Re：hello"},
		// Meaning is preserved rather than mangled into spaces.
		{"Why? Because: yes/no", "Why？ Because：yes／no"},
		// A control character has no look-alike and becomes a separator.
		{"a\x00b", "a b"},
		{"a\nb", "a b"},
		// Ordinary titles are untouched.
		{"Meeting notes", "Meeting notes"},
		{"中文标题：测试", "中文标题：测试"},
		{"a — b", "a — b"},
	}
	for _, tc := range cases {
		if got := Sanitize(tc.in); got != tc.want {
			t.Errorf("Sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizeHasNoIllegalBytes(t *testing.T) {
	// Whatever goes in, the result must be a name every supported platform
	// accepts: no separator, no reserved character, no control character.
	in := "a/b\\c:d*e?f\"g<h>i|j\x01k"
	got := Sanitize(in)
	for _, r := range got {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			t.Fatalf("Sanitize(%q) = %q leaves %q in the name", in, got, r)
		}
		if r < 0x20 || r == 0x7f {
			t.Fatalf("Sanitize(%q) = %q leaves a control character", in, got)
		}
	}
}

func TestSanitizeTrimsAndFallsBack(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"  spaced  ", "spaced"},
		{"trailing dots...", "trailing dots"},
		{"...", "untitled"},
		{"", "untitled"},
		{"\x00\x01", "untitled"},
		{"CON", "_CON"},
		{"nul", "_nul"},
	} {
		if got := Sanitize(tc.in); got != tc.want {
			t.Errorf("Sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The stem must stay within the byte budget, or a long CJK/emoji title cannot
// be created on filesystems that limit a name to 255 bytes.
func TestSanitizeRespectsByteBudget(t *testing.T) {
	long := strings.Repeat("汉", 300)
	got := Sanitize(long)
	if len(got) > maxStemBytes {
		t.Fatalf("stem is %d bytes, want <= %d", len(got), maxStemBytes)
	}
	if !utf8.ValidString(got) {
		t.Fatal("truncation split a rune")
	}
	// Runes are still capped for short multi-byte titles.
	if n := len([]rune(Sanitize(strings.Repeat("a", 200)))); n > maxStemRunes {
		t.Fatalf("stem is %d runes, want <= %d", n, maxStemRunes)
	}
}

// A title that is already a valid name must not be changed by sanitizing, or
// every sync would rename the file again.
func TestSanitizeIsIdempotent(t *testing.T) {
	for _, in := range []string{
		"Why? Because: yes/no",
		`a\b*c"d<e>f|g`,
		strings.Repeat("汉", 300),
		"Meeting notes",
	} {
		once := Sanitize(in)
		if twice := Sanitize(once); twice != once {
			t.Errorf("Sanitize is not idempotent for %q: %q then %q", in, once, twice)
		}
	}
}

func TestTitleSkipsLeadingBlanksAndHeadings(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", "untitled"},
		{"\n\n  hello", "hello"},
		{"# Heading\nbody", "Heading"},
		{"### Deep\nbody", "Deep"},
		// Shortening is Sanitize's job, at a natural break.
		{strings.Repeat("x", 100), strings.Repeat("x", 100)},
	} {
		if got := Title(tc.in); got != tc.want {
			t.Errorf("Title(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Windows reserves device names with any extension and in their superscript
// forms, which a plain map of stem names would miss.
func TestSanitizeWindowsDeviceNames(t *testing.T) {
	reserved := []string{
		"CON", "con", "PRN", "aux", "NUL", "nul ",
		"COM1", "com9", "LPT1", "lpt9",
		"COM1.txt", "nul.md", "aux.markdown",
		"COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³",
		"CONIN$", "conout$",
	}
	for _, in := range reserved {
		got := Sanitize(in)
		if !strings.HasPrefix(got, "_") {
			t.Errorf("Sanitize(%q) = %q, want a leading underscore", in, got)
		}
	}
	// Ordinary names that merely start like a device name stay untouched.
	allowed := []string{"console", "nullify", "COM", "COM10", "lpt", "com0x"}
	for _, in := range allowed {
		if got := Sanitize(in); strings.HasPrefix(got, "_") {
			t.Errorf("Sanitize(%q) = %q, want it untouched", in, got)
		}
	}
	// The stem is what gets the prefix, so the extension still works.
	if got := Sanitize("NUL.md"); !strings.HasPrefix(got, "_NUL") {
		t.Errorf("Sanitize(\"NUL.md\") = %q", got)
	}
}

// A shortened stem ends at a natural break and says so with "…".
func TestSanitizeShortensAtBreak(t *testing.T) {
	long := strings.Repeat("word ", 40) // 200 chars, many breaks
	got := Sanitize(long)
	if !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("long title was not marked as shortened: %q", got)
	}
	body := strings.TrimSuffix(got, ellipsis)
	if strings.HasSuffix(body, " ") || strings.HasSuffix(body, "wor") {
		t.Fatalf("cut mid-word or left a trailing space: %q", got)
	}
	if n := utf8.RuneCountInString(got); n > maxStemRunes {
		t.Fatalf("stem is %d runes, want <= %d", n, maxStemRunes)
	}
	if len(got) > maxStemBytes {
		t.Fatalf("stem is %d bytes, want <= %d", len(got), maxStemBytes)
	}

	// Chinese text breaks at its own punctuation.
	zh := strings.Repeat("这是一句很长的标题，", 20)
	got = Sanitize(zh)
	if !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("long CJK title was not marked as shortened: %q", got)
	}
	if strings.HasSuffix(strings.TrimSuffix(got, ellipsis), "，") {
		t.Fatalf("cut kept the trailing comma: %q", got)
	}
	if len(got) > maxStemBytes {
		t.Fatalf("CJK stem is %d bytes, want <= %d", len(got), maxStemBytes)
	}

	// A single unbroken token has nowhere better to cut, so it is cut hard.
	got = Sanitize(strings.Repeat("x", 300))
	if !strings.HasSuffix(got, ellipsis) || utf8.RuneCountInString(got) > maxStemRunes {
		t.Fatalf("unbroken long title = %q", got)
	}

	// Titles that fit are left alone, marker included.
	if got := Sanitize("A short title"); got != "A short title" {
		t.Fatalf("short title changed: %q", got)
	}
}

// A name that already ends in "…" must not grow another one: the sync compares
// the file name with Sanitize(title) on every pass.
func TestSanitizeEllipsisIsStable(t *testing.T) {
	for _, in := range []string{
		strings.Repeat("word ", 40),
		strings.Repeat("这是一句很长的标题，", 20),
		strings.Repeat("x", 300),
		strings.Repeat("👨‍👩‍👧‍👦", 40),
	} {
		once := Sanitize(in)
		for i := 0; i < 3; i++ {
			next := Sanitize(once)
			if next != once {
				t.Fatalf("not stable after %d passes: %q -> %q", i+1, once, next)
			}
		}
		if strings.HasSuffix(once, ellipsis+ellipsis) {
			t.Fatalf("double ellipsis: %q", once)
		}
	}
}
