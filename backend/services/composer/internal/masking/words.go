package masking

import (
	"regexp"
	"strings"
)

// Numbers in words. In (?i), "i" does not match the Turkish İ and ı.
const (
	turkishNumber = `(?i:b[iİı]r|[iİı]k[iİı]|[üu][çc]|d[öo]rt|be[şs]|alt[ıi]|yed[iİı]|sek[iİı]z|dokuz|on|y[iİı]rm[iİı]|otuz|k[ıi]rk|ell[iİı]|` +
		`altm[ıi][şs]|yetm[iİı][şs]|seksen|doksan|y[üu]z|b[iİı]n|m[iİı]lyon|bu[çc]uk)`
	englishNumber = `(?i:one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|` +
		`twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|hundred|thousand|million)`
	turkishNumbers = turkishNumber + `(?: ?` + turkishNumber + `)*`
	englishNumbers = englishNumber + `(?:(?:[ -]| and )` + englishNumber + `)*`
	wordStart      = `(?:^|[^\p{L}\d'])`
)

var (
	percentInWords = regexp.MustCompile(wordStart + `((?:(?i:y[üu]zde)|%) ?` + turkishNumbers + `(?:'?\p{L}{1,4})?)(?:[^\p{L}]|$)|` +
		wordStart + `(` + englishNumbers + `[ -]?(?:%|(?i:percent|per cent|pct)))(?:[^\p{L}]|$)`)
	moneyInWords = regexp.MustCompile(wordStart + `(` + turkishNumbers + `\)? ?(?:₺|(?i:TL|(?:t[üu]rk )?l[iİı]ra(?:s[iİı])?|dolar|euro|avro|sterl[iİı]n)))(?:'?\p{L}{0,6})(?:[^\p{L}]|$)|` +
		wordStart + `(` + englishNumbers + `\)?[ -]?(?i:TL|(?:turkish )?liras?|dollars?|euros?|pounds?))(?:[^\p{L}]|$)`)

	// "Yüzde yüz pamuk" and "hundred percent cotton" are no offer.
	allOfIt      = regexp.MustCompile(`(?i)^(?:(?:y[üu]zde|%) ?y[üu]z|hundred[ -]?(?:%|percent|per cent|pct))$`)
	offerFollows = regexp.MustCompile(`(?i)^ ?(?:[iİı]nd[iİı]r[iİı]m|off\b|discount)`)
)

// InWords returns the percentages and amounts that a text gives in words, such
// as "yüzde otuz" and "five hundred TL". They have no token, so nothing would
// notice if they were missing from the messages.
func (m Masked) InWords() []string {
	plain := newPlainText(m.Text)
	var found []string
	for _, expr := range []*regexp.Regexp{percentInWords, moneyInWords} {
		for from := 0; from < len(plain.text); {
			at := expr.FindStringSubmatchIndex(plain.text[from:])
			if at == nil {
				break
			}
			start, end := at[2], at[3]
			if start < 0 {
				start, end = at[4], at[5]
			}
			start, end = from+start, from+end
			from = end
			if allOfIt.MatchString(plain.text[start:end]) && !offerFollows.MatchString(plain.text[end:]) {
				continue
			}
			a, b := plain.original(start, end)
			found = append(found, strings.TrimSpace(m.Text[a:b]))
		}
	}
	return found
}
