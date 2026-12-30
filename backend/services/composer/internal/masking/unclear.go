package masking

import (
	"regexp"
	"strings"
)

const (
	month = `(?i:ocak|[şs]ubat|mart|nisan|may[ıi]s|haziran|temmuz|a[ğg]ustos|eyl[üu]l|ekim|kas[ıi]m|aral[ıi]k|` +
		`january|february|march|april|may|june|july|august|september|october|november|december)`
	// What people count, so that the number before it is no part of an amount.
	unit = `(?i:g[üu]n|hafta|ay|y[ıi]l|saat|dakika|taksit|ki[şs]i|adet|[üu]r[üu]n|m[üu][şs]teri|kullan[ıi]c[ıi]|kez|kere|defa|sipari[şs]|al[ıi][şs]veri[şs]|` +
		`days?|weeks?|months?|years?|hours?|minutes?|instal?lments?|people|persons?|customers?|users?|items?|products?|pieces?|times|orders?|purchases?)`
	aDate = `\d{1,2}[./]\d{1,2}[./](?:20)?\d{2}`
)

var (
	// A number or a multiplier next to an amount: the amount may be only a part of
	// what was meant, as in "1234 500 TL" or "iki bin 500 TL".
	partBefore = regexp.MustCompile(`(?:\d+(?:[.,]\d+)*(?i: ?` + shortMultiplier + `)?|(?:\d+ ?|^|[^\p{L}])(?i:` + longMultiplier + `))[\s_.,'/:*-]?$|(?:^|[^\d.,])\d{1,3}[.,] $`)
	partAfter  = regexp.MustCompile(`^ ?(?:\d+(?:[.,]\d+)*|(?i:` + longMultiplier + `|` + shortMultiplier + `)(?:[^\p{L}]|$))`)
	thousands  = regexp.MustCompile(`^\d{3}(?:\D|$)`)

	// Numbers that belong to something else: a date, or a name such as S24.
	otherBefore = regexp.MustCompile(`(?:` + month + `\p{L}* 20\d{2}|(?:^|[^\d.,/])` + aDate + `|(?:^|[^\p{L}\d])\p{Lu}\d+)\s$`)
	otherAfter  = regexp.MustCompile(`^ (?:` + aDate + `(?:\D|$)|\d+(?:-\d+)?(?i: (?:b[iİı]n|thousand))? ?(?:` + unit + `|` + month + `))`)
	smallAfter  = regexp.MustCompile(`^ \d{1,2}\D`)

	endsWithLira = regexp.MustCompile(lira + `$`)
	// "₺500 100 kişiye" is ₺500, but "₺1 500 üzeri" is ₺1500.
	spacedGroup = regexp.MustCompile(` \d{3}$`)
	endsAmount  = regexp.MustCompile(`^(?:$|[^ \p{L}\d]| (?:[^\p{L}\d]|(?i:ve|veya|ya da|and|or|[üu]zer|[üu]st|alt[ıi]|fazla|harca|al[ıi][şs]veri[şs] yap|indirim|hediye|de[ğg]erinde|off|discount|worth|in total|gift)))`)
)

// window is how much of the text next to an amount is looked at.
const window = 64

// UnclearAmounts returns the amounts in lira that may have been read wrongly, as
// written in the text and with the number that stands next to them.
func (m Masked) UnclearAmounts() []string {
	values := map[string]string{}
	for _, t := range m.Tokens {
		if t.Kind == Amount {
			values[t.Name] = t.Value
		}
	}
	var unclear []string
	plain := newPlainText(m.Text)
	for _, at := range Placeholder.FindAllStringSubmatchIndex(plain.text, -1) {
		original, ok := values[plain.text[at[2]:at[3]]]
		if !ok {
			continue
		}
		value := Plain(original)
		from := max(0, at[0]-window)
		before, after := plain.text[from:at[0]], plain.text[at[1]:min(len(plain.text), at[1]+window)]
		signLast := endsWithLira.MatchString(value)

		_, err := ParseLira(value)
		found := err != nil && !rangeSign.MatchString(value) || !signLast && spacedGroup.MatchString(value) && !endsAmount.MatchString(after)
		start, end := at[0], at[1]
		// "3. 500 TL" can be 3500, but "2026. 500 TL" and "3. 50 TL" cannot.
		if part := partBefore.FindStringIndex(before); part != nil && !otherBefore.MatchString(before) &&
			(!strings.HasSuffix(before, ". ") && !strings.HasSuffix(before, ", ") || thousands.MatchString(value)) {
			start, found = from+part[0], true
		}
		if part := partAfter.FindStringIndex(after); part != nil && !(otherAfter.MatchString(after) && (signLast || smallAfter.MatchString(after))) {
			end, found = at[1]+part[1], true
		}
		if found {
			quote := original
			if start < at[0] {
				a, b := plain.original(start, at[0])
				quote = m.Text[a:b] + quote
			}
			if end > at[1] {
				a, b := plain.original(at[1], end)
				quote += m.Text[a:b]
			}
			unclear = append(unclear, strings.Trim(quote, " \n,;:()"))
		}
	}
	return unclear
}
