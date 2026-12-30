package masking

import (
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// plainText is a text in the one spelling that the expressions know. It is only
// used to find and read values: what is stored and shown is the original.
type plainText struct {
	text string
	// The place of each byte in the original text.
	starts, ends []int
}

// Plain returns a text with plain spaces, dashes, quotes, digits and percent
// signs, without invisible characters.
func Plain(text string) string { return newPlainText(text).text }

func newPlainText(original string) plainText {
	var p plainText
	var text []byte
	previous := rune(0)
	for start := 0; start < len(original); {
		// A letter and its separate accents belong together.
		size := norm.NFC.NextBoundaryInString(original[start:], true)
		if size <= 0 {
			_, size = utf8.DecodeRuneInString(original[start:])
		}
		end := start + size
		for _, r := range norm.NFC.String(original[start:end]) {
			next, _ := utf8.DecodeRuneInString(original[end:])
			r = plainRune(r)
			switch {
			case r < 0:
				continue
			case r == '—' && !(unicode.IsLetter(previous) && unicode.IsLetter(next)):
				r = '-' // otherwise it separates two words
			case unicode.IsSpace(previous) && unicode.IsSpace(r):
				// Several spaces count as one, and as a line break if there is one.
				p.ends[len(p.ends)-1] = end
				if r == '\n' {
					text[len(text)-1], previous = '\n', r
				}
				continue
			}
			text = utf8.AppendRune(text, r)
			for range utf8.RuneLen(r) {
				p.starts, p.ends = append(p.starts, start), append(p.ends, end)
			}
			previous = r
		}
		start = end
	}
	p.text = string(text)
	return p
}

// original returns the place in the original text of a part of the plain one.
func (p plainText) original(start, end int) (int, int) {
	return p.starts[start], p.ends[end-1]
}

// plainRune returns -1 for a character that cannot be seen.
func plainRune(r rune) rune {
	// The full-width forms of ASCII.
	if r >= '！' && r <= '～' {
		r -= '！' - '!'
	}
	switch r {
	case '\n', '\r', '\u0085', '\u2028', '\u2029':
		return '\n'
	case '‘', '’', '‛', '′', 'ʼ', '`', '´':
		return '\''
	case '“', '”', '„', '‟', '″', '«', '»':
		return '"'
	case '٪', '﹪':
		return '%'
	case '￥':
		return '¥'
	case '￡':
		return '£'
	case '―', '⸺', '⸻':
		return '—'
	case '—':
		return r
	case '−', '⁃', '˗':
		return '-'
	case '·', '•', '∙', '‧', '․', '｡':
		return '.'
	case '\u034f', '\u20e3', '\u115f', '\u1160', '\u3164', '\uffa0':
		return -1
	}
	switch {
	case unicode.IsSpace(r):
		return ' '
	case unicode.Is(unicode.Pd, r):
		return '-'
	case unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Variation_Selector, r):
		return -1
	case r > unicode.MaxASCII && unicode.IsDigit(r):
		return plainDigit(r)
	}
	return r
}

// plainDigit reads a digit of another script. Unicode keeps the digits 0 to 9 of
// a script together and in order.
func plainDigit(r rune) rune {
	for _, digits := range unicode.Nd.R16 {
		if r >= rune(digits.Lo) && r <= rune(digits.Hi) {
			return '0' + (r-rune(digits.Lo))%10
		}
	}
	for _, digits := range unicode.Nd.R32 {
		if r >= rune(digits.Lo) && r <= rune(digits.Hi) {
			return '0' + (r-rune(digits.Lo))%10
		}
	}
	return r
}
