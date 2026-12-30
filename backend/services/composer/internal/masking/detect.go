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
	IBAN       Kind = "iban"
)

// Identifies reports whether a value identifies a person or an account. Such a
// value never belongs in a message, whatever the model says.
func (k Kind) Identifies() bool { return k == NationalID || k == Card || k == IBAN }

// The expressions see only plain text, see Plain. In (?i), "i" does not match the
// Turkish İ and ı, and \b knows only ASCII letters.
const (
	number = `\d+(?:[.,]\d+)*`
	// Thousands can also be grouped by spaces or apostrophes: 2 500,50.
	quantity = `(?:\d{1,3}(?:[ ']\d{3})+(?:[.,]\d{1,2})?|` + number + `)`
	// Words that multiply the number before them.
	longMultiplier  = `(?:y[üu]z|hundred|b[iİı]n|thousand|m[iİı]lyon|million|m[iİı]lyar|billion)`
	shortMultiplier = `(?:k|mn|mio|m|bn)`
	multipliers     = `(?i:(?: ?(?:` + longMultiplier + `|` + shortMultiplier + `))+)`
	half            = `(?i: bu[çc]uk)?`
	term            = quantity + half + multipliers
	// 500, 2 500, 5 bin, 2 bin 500, 3 milyon 500 bin.
	money = `(?:` + term + ` ?)*` + quantity + half + multipliers + `?(?:,-)?` // 500,-

	lira     = `(?:₺|(?i:Y?TL|T\.L\.?|(?:t[üu]rk )?l[iİı]ra(?:s[iİı])?)|TRY\b)`
	liraSign = `(?:₺|(?i:TL)|\bTRY)`
	between  = `(?:\s?-\s?| (?i:ile|ila) )`

	// What shows that a number after a dash belongs to a range, unlike in
	// "%20 - 30 Ağustos'a kadar".
	rangeEnd      = `(?: ?(?i:aras|indirim|discount|off\b)|[.,;:!?)](?:\D|$)|\n|$)`
	percentEnd    = `%?\d{1,2}(?:[.,]\d)?`
	thousandsOnly = `(?:\d{1,3}(?:[.,]\d{3})+|\d{3,})`

	foreignSign = `(?:[$€£¥₽]|(?i:USD|EUR|GBP|CHF))`
	foreign     = `(?:[$€£¥₽]|(?i:(?:amerikan |abd )?(?:(?:USD|EUR|GBP|CHF|dollars?|euros?|euroluk|pounds?|yen)\b|` +
		`dolar\p{L}*|avro\p{L}*|sterlin\p{L}*|rubl[ei]\p{L}*|riyal\p{L}*|dirham\p{L}*|dinar\p{L}*|manat\p{L}*)))`

	upper    = `A-ZÇĞİÖŞÜ`
	codeWord = `(?i:kodunu|koduyla|kodlu|kodu|kod|kuponu|kupon|coupon|code)`

	domain = `[\p{L}\d-]+(?:\.[\p{L}\d-]+)*\.(?:com|net|org|io|co|tr|app|shop|store|info|biz|me|ly|link)\b`

	// What people put between the parts of a phone or card number.
	gap   = `[\s./()_-]{0,3}`
	local = `[2-58]\d{2}`
)

// afterSign matches an amount that follows its currency. There is no word after
// it that shows where it ends, so "₺5 bin 3 gün" is ₺5 bin.
func afterSign(sign string) string {
	sign += `\s?`
	const suffix = `(?:'?(?i:l[iİıuü]k|[dt][ea]n?|y?[ea]|[iİıuü]n?))?`
	const long = quantity + `(?i:(?: ?` + longMultiplier + `)+|k|mn|m|bn)`
	return `(` + sign + quantity + `-` + number + `)(?:\D|$)` +
		`|(` + sign + quantity + between + thousandsOnly + `)` + rangeEnd +
		`|(` + sign + `(?:` + long + ` ?)+` + long + `)` + suffix + `(?:[^\p{L}\d]|$)` +
		`|(` + sign + long + ` ?\d{3})(?:[^\p{L}\d]|$)` +
		`|(` + sign + long + `)` + suffix + `(?:[^\p{L}\d]|$)` +
		`|(` + sign + quantity + `)(?:\D|$)` +
		`|(` + sign + number + `)`
}

// span is a detected value: text[start:end].
type span struct {
	kind       Kind
	start, end int
}

// detectors run in this order, and a value belongs to the first one that finds it.
// If an expression has groups, only the group that matched is the value.
var detectors = []struct {
	kind   Kind
	expr   *regexp.Regexp
	accept func(value string) bool
}{
	// A code or link can contain any other value, so these two come first.
	{kind: Coupon, expr: regexp.MustCompile(codeWord + `\s*[:=]?\s*["']([^"'\s]{3,40})["']`), accept: isCode},
	{kind: Link, expr: regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s'"<>()` + taken + `]+|` + domain + `(?::\d+)?[/?#][^\s'"<>()` + taken + `]*`)},
	{kind: Email, expr: regexp.MustCompile(`[\p{L}\d._%+-]+@[\p{L}\d-]+(?:\.[\p{L}\d-]+)+`)},
	{kind: Link, expr: regexp.MustCompile(`(?i)` + domain)},
	// A Turkish IBAN, also with a digit too few, or without its letters.
	{kind: IBAN, expr: regexp.MustCompile(`(?i:TR)` + gap + `\d(?:[ .-]?\d){21,23}|\d{2}(?:[ .-]?\d{4}){5}[ .-]?\d{2}`)},
	{kind: IBAN, expr: regexp.MustCompile(`[A-Z]{2}\d{2}(?: ?[A-Z\d]{4}){2,7}(?: ?[A-Z\d]{1,3})?`), accept: isIBAN},
	{kind: Phone, expr: regexp.MustCompile(
		// With the country code, in any grouping.
		`(?:\((?:\+|00) ?90\)|(?:\+|00) ?90)` + gap + `(?:0` + gap + `)?(?:\d` + gap + `){9}\d` +
			`|(?:\((?:(?:90|0)` + gap + `)?` + local + `\)|(?:(?:90|0)` + gap + `)?` + local + `)` + gap + `\d{3}` + gap + `\d{2}` + gap + `\d{2}` +
			`|\(?0` + gap + local + gap + `(?:\d{2}` + gap + `\d{3}` + gap + `\d{2}|\d{2}` + gap + `\d{2}` + gap + `\d{3}|\d{4}` + gap + `\d{3})` +
			`|0(?: \d){10}|444` + gap + `\d` + gap + `\d{3}|444` + gap + `\d{2}` + gap + `\d{2}` +
			`|\+\d{1,3}(?:[\s.()-]{0,2}\d){7,12}`)},
	{kind: Card, expr: regexp.MustCompile(`\d{4}(?:[ .-]{1,3}\d{4}){3}[ .-]{1,3}\d{3}`), accept: isCard},
	{kind: Card, expr: regexp.MustCompile(`\d{4}(?:[ ./-]{0,3}\d{4}){3}|\d{4}[ .-]{1,3}\d{6}[ .-]{1,3}\d{5}|\d{13,19}`)},
	{kind: NationalID, expr: regexp.MustCompile(`[1-9]\d{10}|[1-9]\d{2}[ .-]\d{3}[ .-]\d{3}[ .-]\d{2}`)},
	// In this order, so that "3 %20" is %20 and "20% 3" is 20%.
	{kind: Discount, expr: regexp.MustCompile(`((?:% ?|(?i:y[üu]zde) ?)` + number + between + percentEnd + `)` + rangeEnd)},
	{kind: Discount, expr: regexp.MustCompile(`%` + number + `(?:-%?` + number + `)?`)},
	{kind: Discount, expr: regexp.MustCompile(`(?:` + number + `-)?` + number + `\s?%`)},
	{kind: Discount, expr: regexp.MustCompile(`%\s` + number + `|(?i:y[üu]zde)\s?` + number + `(?:-` + number + `)?|(?:` + number + `-)?` + number + `[\s-]?(?i:percent|per cent|pct\b)`)},
	{kind: Amount, expr: regexp.MustCompile(`(?:₺ ?)?(?:` + money + between + `)?` + money + `[\s-]?` + lira)},
	{kind: Amount, expr: regexp.MustCompile(afterSign(liraSign))},
	{kind: Foreign, expr: regexp.MustCompile(money + `[\s-]?` + foreign)},
	{kind: Foreign, expr: regexp.MustCompile(afterSign(foreignSign))},
	// A code in capitals after its name, before its name, and on its own
	// if it mixes capitals and digits.
	{kind: Coupon, expr: regexp.MustCompile(codeWord + `(?:\s*[:=]\s*|\s+)([` + upper + `\d][` + upper + `\d_-]{2,39})`), accept: isCode},
	{kind: Coupon, expr: regexp.MustCompile(`([` + upper + `\d][` + upper + `\d_-]{2,39})["']?\s+` + codeWord), accept: isCode},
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

// isCard checks the last digit, which depends on the others (Luhn).
func isCard(value string) bool {
	digits, sum := onlyDigits(value), 0
	for i := range len(digits) {
		digit := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			digit *= 2
		}
		sum += digit/10 + digit%10
	}
	return sum%10 == 0
}

// isIBAN checks the two check digits, so that text in capitals is no IBAN.
func isIBAN(value string) bool {
	value = strings.ReplaceAll(value, " ", "")
	rest := 0
	for _, r := range value[4:] + value[:4] {
		if r >= 'A' {
			rest = (rest*100 + int(r-'A') + 10) % 97
		} else {
			rest = (rest*10 + int(r-'0')) % 97
		}
	}
	return rest == 1
}

// taken replaces a value that is already found. No expression matches it.
const taken = "\x01"

// detect returns the values to mask, in the order of the text and without overlaps.
func detect(text string) []span {
	plain := newPlainText(text)
	var found []span
	left := plain.text
	for _, d := range detectors {
		for from := 0; from < len(left); {
			match := d.expr.FindStringSubmatchIndex(left[from:])
			if match == nil {
				break
			}
			s := span{d.kind, from + match[0], from + match[1]}
			for i := 2; i < len(match); i += 2 {
				if match[i] >= 0 {
					s.start, s.end = from+match[i], from+match[i+1]
				}
			}
			if d.kind == Link || d.kind == Coupon {
				s.end = s.start + len(strings.TrimRight(left[s.start:s.end], ".,;:!?-_"))
			}
			if s.end <= s.start || strings.Contains(left[s.start:s.end], taken) || !separate(plain.text, s) || (d.accept != nil && !d.accept(left[s.start:s.end])) {
				// A value can still begin inside of it.
				_, size := utf8.DecodeRuneInString(left[from+match[0]:])
				from += match[0] + size
				continue
			}
			found = append(found, s)
			left = left[:s.start] + strings.Repeat(taken, s.end-s.start) + left[s.end:]
			from = s.end
		}
	}
	slices.SortFunc(found, func(a, b span) int { return a.start - b.start })
	// Two values can share a character of the original text, such as a sign with an
	// accent. It belongs to the first one.
	spans, last := found[:0], 0
	for _, s := range found {
		s.start, s.end = plain.original(s.start, s.end)
		if s.start = max(s.start, last); s.start < s.end {
			spans, last = append(spans, s), s.end
		}
	}
	return spans
}

var severalNumbers = regexp.MustCompile(`^` + number + `\D+\d`)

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
		// "500 TLlik" still contains an amount, but the 20 of "YAZ20 500 TL" is not
		// a part of it.
		return !unicode.IsLetter(before) || !severalNumbers.MatchString(text[s.start:s.end])
	case Link:
		return before != '@' && !unicode.IsLetter(before) && !unicode.IsLetter(after)
	case Phone, Card, NationalID, IBAN:
		return !unicode.IsUpper(before) && !unicode.IsUpper(after) // "tel0532...", "...67den"
	default:
		return !unicode.IsLetter(before) && !unicode.IsLetter(after)
	}
}
