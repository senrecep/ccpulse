package render

import (
	"strings"
	"unicode/utf8"
)

// Clean strips control characters and bidi overrides from external strings before they are printed.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
			r == 0x200e || r == 0x200f || r == 0x061c || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
}

// escEnd returns the index just past the escape sequence starting at s[i] (ESC).
func escEnd(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[':
		j := i + 2
		for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
			j++
		}
		return min(j+1, len(s))
	case ']':
		if k := strings.Index(s[i:], "\x1b\\"); k >= 0 {
			return i + k + 2
		}
		return len(s)
	}
	return i + 2
}

// Strip removes ANSI and OSC 8 sequences.
func Strip(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = escEnd(s, i)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// runeWidth: Nerd Font PUA and box/arrow glyphs are 1 column; East Asian wide and emoji are 2.
func runeWidth(r rune) int {
	switch {
	case r < 0x20, r >= 0x300 && r <= 0x36f, r >= 0x200b && r <= 0x200d, r == 0xfe0f:
		return 0
	case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe4f, r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6, r >= 0x1f000 && r <= 0x1faff,
		r == 0x231a, r == 0x231b, r >= 0x23e9 && r <= 0x23f3, r == 0x25fd, r == 0x25fe,
		r >= 0x2600 && r <= 0x27bf, r == 0x2b1b, r == 0x2b1c, r == 0x2b50, r == 0x2b55,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

// Width is the display width of s, ignoring escape sequences.
func Width(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = escEnd(s, i)
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		n += runeWidth(r)
		i += sz
	}
	return n
}

// Truncate hard-cuts s to max columns, ending in "…" and closing any open style or link.
func Truncate(s string, max int) string {
	if Width(s) <= max {
		return s
	}
	var b strings.Builder
	n := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			j := escEnd(s, i)
			b.WriteString(s[i:j])
			i = j
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if n+runeWidth(r) > max-1 {
			break
		}
		n += runeWidth(r)
		b.WriteString(s[i : i+sz])
		i += sz
	}
	b.WriteString("…")
	if strings.Contains(s, "\x1b]8;;") {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	if strings.Contains(s, "\x1b[") {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
