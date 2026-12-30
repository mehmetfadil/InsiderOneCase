package masking

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind is the type of a masked value. It is also the first part of a token's name.
type Kind string

const (
	Discount   Kind = "discount" // a percentage
	Amount     Kind = "amount"   // money in Turkish lira
	Foreign    Kind = "currency" // money in another currency
	Coupon     Kind = "coupon"
	Phone      Kind = "phone"
	Email      Kind = "email"
	Link       Kind = "link"
	NationalID Kind = "national_id"
	Card       Kind = "card"
)

const (
	number     = `\d+(?:[.,]\d+)*`
	multiplier = `(?:\s?(?i:bin|milyon|k|thousand|million))?`
	upper      = `A-ZÇĞİÖŞÜ`
	codeWord   = `(?i:kodunu|koduyla|kodlu|kodu|kod|kuponu|kupon|coupon|code)`
)

// span is a detected value: text[start:end].
type span struct {
	kind       Kind
	start, end int
}

// detectors run in this order, and a value belongs to the first one that finds it.
// If an expression has a group, only the group is the value.
var detectors = []struct {
	kind   Kind
	expr   *regexp.Regexp
	accept func(value string) bool
}{
	{kind: Link, expr: regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s'"’”<>()]+`)},
	{kind: Email, expr: regexp.MustCompile(`[\p{L}\d._%+-]+@[\p{L}\d-]+(?:\.[\p{L}\d-]+)+`)},
	{kind: Link, expr: regexp.MustCompile(`(?i)[\p{L}\d-]+(?:\.[\p{L}\d-]+)*\.(?:com|net|org|io|co|tr|app|shop|store|info|biz|me|ly|link)\b(?:/[^\s'"’”<>()]*)?`)},
	{kind: Phone, expr: regexp.MustCompile(`(?:(?:\+|00)?90[\s.-]?|0[\s.-]?)?\(?[2-58]\d{2}\)?[\s.-]?\d{3}[\s.-]?\d{2}[\s.-]?\d{2}` +
		`|444[\s.-]?\d[\s.-]?\d{3}|444[\s.-]?\d{2}[\s.-]?\d{2}|\+\d{1,3}(?:[\s.()-]{0,2}\d){7,12}`)},
	{kind: Card, expr: regexp.MustCompile(`\d{4}(?:[ -]\d{4}){3}(?:[ -]\d{1,3})?|\d{4}[ -]\d{6}[ -]\d{5}|\d{13,19}`)},
	{kind: NationalID, expr: regexp.MustCompile(`[1-9]\d{10}`)},
	// In this order, so that "3 %20" is %20 and "20% 3" is 20%.
	{kind: Discount, expr: regexp.MustCompile(`%` + number + `(?:[-–]%?` + number + `)?`)},
	{kind: Discount, expr: regexp.MustCompile(`(?:` + number + `[-–])?` + number + `\s?%`)},
	{kind: Discount, expr: regexp.MustCompile(`%\s` + number + `|(?i:yüzde)\s+` + number + `|` + number + `\s?(?i:percent|per cent)`)},
	{kind: Amount, expr: regexp.MustCompile(`₺\s?` + number + multiplier +
		`|(?:` + number + `\s?[-–]\s?)?` + number + multiplier + `\s?(?:₺|(?i:TL|l[iİı]ra)|TRY\b)|(?i:TL)\s?` + number)},
	{kind: Foreign, expr: regexp.MustCompile(`[$€£¥₽]\s?` + number + multiplier + `|(?i:USD|EUR|GBP|CHF)\s?` + number +
		`|` + number + multiplier + `\s?(?:[$€£¥₽]|(?i:(?:USD|EUR|GBP|CHF|dollars?|euros?|euroluk|pounds?|yen)\b|dolar\p{L}*|avro\p{L}*|sterlin\p{L}*|rubl[ei]\p{L}*|riyal\p{L}*|dirham\p{L}*|dinar\p{L}*|manat\p{L}*))`)},
	// A code after its name, quoted or in capitals, before its name, and on its own
	// if it mixes capitals and digits.
	{kind: Coupon, expr: regexp.MustCompile(codeWord + `\s*[:=]?\s*["“‘']([^"“”‘’'\s]{3,40})["”’']`), accept: isCode},
	{kind: Coupon, expr: regexp.MustCompile(codeWord + `(?:\s*[:=]\s*|\s+)([` + upper + `\d][` + upper + `\d_-]{2,39})`), accept: isCode},
	{kind: Coupon, expr: regexp.MustCompile(`([` + upper + `\d][` + upper + `\d_-]{2,39})["”’']?\s+` + codeWord), accept: isCode},
	{kind: Coupon, expr: regexp.MustCompile(`[` + upper + `][` + upper + `_-]*\d[` + upper + `\d_-]*`), accept: func(value string) bool {
		return utf8.RuneCountInString(value) >= 4
	}},
}

// Words in capitals that stand next to "code" without being one.
var notCodes = []string{
	"SMS", "EMAIL", "E-MAIL", "MAIL", "QR", "PIN", "TC", "KDV", "PROMO", "DISCOUNT", "COUPON", "CODE", "KUPON",
	"KOD", "KODU", "INDIRIM", "İNDİRİM", "INDİRİM", "KAMPANYA", "PROMOSYON", "THE", "USE", "WITH", "YOUR", "FOR",
	"AND", "THIS", "BİR", "BIR", "İLE", "ILE", "İÇİN", "ICIN",
}

func isCode(value string) bool {
	if slices.Contains(notCodes, value) {
		return false
	}
	// A short number next to "code" is more likely a count.
	return len(value) >= 5 || strings.IndexFunc(value, unicode.IsLetter) >= 0
}

// detect returns the values to mask, in the order of the text and without overlaps.
func detect(text string) []span {
	var found []span
	for _, d := range detectors {
		for _, match := range d.expr.FindAllStringSubmatchIndex(text, -1) {
			s := span{d.kind, match[0], match[1]}
			if len(match) > 2 {
				s.start, s.end = match[2], match[3]
			}
			if d.kind == Link || d.kind == Coupon {
				s.end = s.start + len(strings.TrimRight(text[s.start:s.end], ".,;:!?-_"))
			}
			overlaps := slices.ContainsFunc(found, func(other span) bool { return s.start < other.end && other.start < s.end })
			if overlaps || !separate(text, s) || (d.accept != nil && !d.accept(text[s.start:s.end])) {
				continue
			}
			found = append(found, s)
		}
	}
	slices.SortFunc(found, func(a, b span) int { return a.start - b.start })
	return found
}

// separate reports whether a match is not just a part of a longer number or word.
func separate(text string, s span) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:s.start])
	after, _ := utf8.DecodeRuneInString(text[s.end:])
	first, _ := utf8.DecodeRuneInString(text[s.start:])
	last, _ := utf8.DecodeLastRuneInString(text[:s.end])
	if unicode.IsDigit(first) && unicode.IsDigit(before) || unicode.IsDigit(last) && unicode.IsDigit(after) {
		return false
	}
	switch s.kind {
	case Discount, Amount, Foreign:
		return true // "500 TLlik" still contains an amount
	default:
		return !unicode.IsLetter(before) && !unicode.IsLetter(after)
	}
}
