// Package masking replaces sensitive values with numbered tokens such as
// {{discount_1}} before a text goes to Claude, and fills them back in afterwards.
package masking

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Role is what a value in the brief is for.
type Role string

const (
	RoleAudience Role = "audience" // part of the audience rule, never in a message
	RoleOffer    Role = "offer"    // belongs in the messages
	RoleIgnored  Role = "ignored"  // not used at all
)

// Token stands for one masked value.
type Token struct {
	Name  string `json:"name"` // such as discount_1, without braces
	Kind  Kind   `json:"kind"`
	Value string `json:"value"`          // as written in the text
	Role  Role   `json:"role,omitempty"` // empty until the audience is known
}

// Placeholder is the token as it appears in a text.
func (t Token) Placeholder() string { return "{{" + t.Name + "}}" }

// Masked is a text without its sensitive values.
type Masked struct {
	Text   string
	Tokens []Token
}

// Variables are filled in for each person when a campaign is approved.
var Variables = []string{"first_name", "last_name", "city"}

// Placeholder matches every {{...}}. The interface finds variables the same way.
var Placeholder = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)

var braces = strings.NewReplacer("{", "", "}", "")

// Mask gives each occurrence of a value its own token, because two equal
// amounts can have different roles.
func Mask(text string) Masked {
	var m Masker
	masked := m.Mask(text)
	return Masked{Text: masked, Tokens: m.Tokens}
}

// Masker masks several texts with one numbering.
type Masker struct {
	// Reuse gives equal values the same token.
	Reuse  bool
	Tokens []Token
}

// Mask replaces the values in a text. Braces are removed, except those of a
// variable, so that typed text cannot be mistaken for a token.
func (m *Masker) Mask(text string) string {
	text = withoutBraces(text)
	var b strings.Builder
	last := 0
	for _, s := range detect(text) {
		b.WriteString(text[last:s.start])
		b.WriteString(m.token(s.kind, text[s.start:s.end]).Placeholder())
		last = s.end
	}
	b.WriteString(text[last:])
	return b.String()
}

func (m *Masker) token(kind Kind, value string) Token {
	count := 1
	for _, t := range m.Tokens {
		if t.Kind != kind {
			continue
		}
		if m.Reuse && canonical(kind, t.Value) == canonical(kind, value) {
			return t
		}
		count++
	}
	t := Token{Name: fmt.Sprintf("%s_%d", kind, count), Kind: kind, Value: value}
	m.Tokens = append(m.Tokens, t)
	return t
}

func withoutBraces(text string) string {
	var b strings.Builder
	last := 0
	for _, match := range Placeholder.FindAllStringSubmatchIndex(text, -1) {
		// Of "{{{{city}}" only the inner part is a variable.
		inner := match[2] + strings.LastIndex(text[match[2]:match[3]], "{") + 1
		if inner-2 < last || text[inner-2:inner] != "{{" || !slices.Contains(Variables, text[inner:match[3]]) {
			continue
		}
		b.WriteString(braces.Replace(text[last : inner-2]))
		b.WriteString(text[inner-2 : match[1]])
		last = match[1]
	}
	b.WriteString(braces.Replace(text[last:]))
	return b.String()
}

// Fill puts the real values back.
func Fill(text string, tokens []Token) string {
	return Placeholder.ReplaceAllStringFunc(text, func(placeholder string) string {
		for _, t := range tokens {
			if t.Placeholder() == placeholder {
				return t.Value
			}
		}
		return placeholder
	})
}

// FillPartial fills in the beginning of a text that is still being received. It
// stops before anything that is, or may become, an unknown or incomplete token.
func FillPartial(text string, tokens []Token) string {
	for start := 0; ; {
		open := strings.Index(text[start:], "{")
		if open < 0 {
			return Fill(text, tokens)
		}
		open += start
		match := Placeholder.FindStringSubmatchIndex(text[open:])
		if match == nil || match[0] != 0 || !known(text[open+match[2]:open+match[3]], tokens) {
			return Fill(text[:open], tokens)
		}
		start = open + match[1]
	}
}

func known(name string, tokens []Token) bool {
	return slices.Contains(Variables, name) || slices.ContainsFunc(tokens, func(t Token) bool { return t.Name == name })
}

// Find returns the values in a text that would be masked.
func Find(text string) []Token {
	var found []Token
	for _, s := range detect(text) {
		found = append(found, Token{Kind: s.kind, Value: text[s.start:s.end]})
	}
	return found
}

// Equal reports whether two values are the same in another spelling, such as
// %30 and 30%.
func Equal(a, b Token) bool {
	return a.Kind == b.Kind && canonical(a.Kind, a.Value) == canonical(b.Kind, b.Value)
}

func canonical(kind Kind, value string) string {
	switch kind {
	case Discount:
		// A range keeps its dash, so 20-30% is not 2030%.
		return strings.Map(func(r rune) rune {
			switch {
			case unicode.IsDigit(r) || r == '-':
				return r
			case r == '–':
				return '-'
			case r == '.' || r == ',':
				return '.'
			}
			return -1
		}, value)
	case Amount:
		if minor, err := ParseLira(value); err == nil {
			return strconv.FormatInt(minor, 10)
		}
	case Phone:
		digits := onlyDigits(value)
		return digits[max(0, len(digits)-10):]
	case NationalID, Card:
		return onlyDigits(value)
	case Coupon:
		return value
	}
	return strings.ToLower(value)
}

func onlyDigits(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, value)
}

var (
	amountParts  = regexp.MustCompile(`^\D*?(` + number + `)\s?((?i:bin|milyon|k|thousand|million)\b)?[^\d]*$`)
	errNotAmount = errors.New("not a single amount")
)

// ParseLira returns an amount such as "1.500,50 TL" in kuruş. It understands
// Turkish and English separators. A range is an error.
func ParseLira(value string) (int64, error) {
	parts := amountParts.FindStringSubmatch(value)
	if parts == nil {
		return 0, errNotAmount
	}
	whole, fraction := parts[1], ""
	// The last separator starts the decimals, unless it groups thousands.
	if i := strings.LastIndexAny(whole, ".,"); i >= 0 {
		repeated := strings.Count(whole, whole[i:i+1]) > 1
		mixed := strings.ContainsAny(whole[:i], ".,") && !repeated
		if mixed || (!repeated && len(whole)-i-1 != 3) {
			whole, fraction = whole[:i], whole[i+1:]
		}
	}
	whole = onlyDigits(whole)
	factor := int64(100)
	switch strings.ToLower(parts[2]) {
	case "bin", "k", "thousand":
		factor *= 1_000
	case "milyon", "million":
		factor *= 1_000_000
	}
	if len(whole) > 9 || len(fraction) > 6 {
		return 0, errNotAmount
	}
	minor, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, errNotAmount
	}
	minor *= factor
	for _, digit := range fraction {
		factor /= 10
		minor += int64(digit-'0') * factor
	}
	return minor, nil
}
