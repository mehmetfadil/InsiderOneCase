package audience

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The expressions see text without capitals and accents. Turkish suffixes are
// left open at the end of a word.
const (
	timeUnit = `(?:day|week|month|year|gun|hafta|ay|yil)`
	// A whole calendar year, such as "2026 yılında" and "during 2026".
	aYear     = `(?:19|20)\d\d`
	wholeYear = `(?:\b` + aYear + `(?: yil(?:inda(?:ki)?| ?i (?:icinde|icerisinde|boyunca|suresince|zarfinda))|'?[dt][ae](?:ki)?| (?:icinde|icerisinde|boyunca))\b|` +
		`\b(?:in|during|within|throughout) (?:the )?(?:year )?` + aYear + `\b)`
	amountOf = `(?:\d+|an?|one|two|three|four|five|six|bir|iki|uc|dort|bes|alti)`
	// "last 30 days", "geçen ay" and "since May" can stand anywhere in a sentence.
	clearPeriod = wholeYear + `|\b(?:last|past|previous|this|son|gecen|gectigimiz|onceki|bu) (?:\w+ ){0,3}?` + timeUnit + `[a-z]*(?: icinde| boyunca)?|` +
		`\b` + amountOf + ` (?:bucuk )?(?:gun|hafta|ay|yil)d[iu]r\b|\b(?:gun|hafta|ay|yil)lard[iu]r\b|\buzun (?:sure|zaman)d[iu]r\b|` +
		`\bsince \w+(?: \d+)?|\b\w+(?:'?[dt][ae]n| \w+[dt][ae]n) beri\b|\b(?:recently|lately|son zamanlarda|yakin zamanda)\b`
	buy = `(?:bought|buy|purchased?|ordered?|shopped|made (?:a|any) (?:purchase|order))`
)

var (
	sentenceEnd = regexp.MustCompile(`[.!?]+(?: |$)`)
	// "never bought", "hiç alışveriş yapmayan", "bought nothing at all" and so on.
	neverBought = regexp.MustCompile(`\bnever (?:\w+ )?` + buy + `\b|\bever (?:buying|purchasing|ordering)\b|` +
		`\b(?:bought|purchased|ordered) nothing at all\b|(?:\bnot|n't) (?:\w+ )?` + buy + ` (?:\w+ )?at all\b|\bno (?:purchases?|orders?) at all\b|` +
		`\b(?:hic|hicbir|daha once)(?: \w+){0,3}? (?:(?:alisveris|siparis)i? (?:yapma|verme|etme|olma|yok|bulunma)|satin alma(?:yan|di|mis|yip))[a-z]*|` +
		`\bhic(?:bir| bir)? (?:sey |urun )?alma(?:yan|di|mis|yip)[a-z]*`)
	period = regexp.MustCompile(clearPeriod)
	// "for 30 days" can also be about the offer, so it has to be next to the purchase.
	periodBefore = regexp.MustCompile(`\b(` + amountOf + ` ` + timeUnit + `[a-z]* (?:icinde|boyunca)|(?:within|for|in|over) (?:the )?` + amountOf + ` ` + timeUnit + `s?),?(?: \S+)? ?$`)
	periodAfter  = regexp.MustCompile(`^(?: (?:anything|something|from|with|us|in|our|the|shop|store|again))*? ((?:within|for|in|over) (?:the )?` + amountOf + ` ` + timeUnit + `s?\b)`)

	cart = regexp.MustCompile(`\b(?:sepet|cart|basket|ekle|added)`)
	// Words that begin another part of a sentence. A Turkish "ve" also joins
	// cities, and there the period comes before its own verb.
	joint     = regexp.MustCompile(`,|\b(?:but|and|without|who|that|yet|ama|fakat|ancak)\b`)
	jointOrVe = regexp.MustCompile(joint.String() + `|\bve\b`)
)

// Never is what a brief says about people who never bought anything.
type Never struct {
	// Ever is true without a period for the purchases: no purchase ever, even if
	// the brief has a period for something else, as in "added to cart in the last
	// 30 days but never bought anything".
	Ever bool
	// Phrase and Period are in the words of the brief. In "son 30 günde hiç
	// alışveriş yapmayanlar" the period belongs to the purchases.
	Phrase, Period string
}

// ReadNever looks for "never", "hiç", "hiçbir" and "nothing at all" about purchases.
func ReadNever(brief string) Never {
	text := []rune(norm.NFC.String(strings.Join(strings.Fields(brief), " ")))
	folded := foldRunes(text)
	var found Never
	start := 0
	for _, end := range append(sentenceEnd.FindAllStringIndex(folded, -1), []int{len(folded), len(folded)}) {
		sentence, words := folded[start:end[0]], text[start:end[0]]
		start = end[1]
		for _, never := range neverBought.FindAllStringIndex(sentence, -1) {
			own := ownPeriod(sentence, never)
			if own != nil && found.Phrase != "" {
				continue
			}
			found.Phrase, found.Period = string(words[never[0]:never[1]]), ""
			if own == nil {
				found.Ever = true
				return found
			}
			found.Period = string(words[own[0]:own[1]])
		}
	}
	return found
}

// ownPeriod finds the period of a purchase phrase. A period belongs to the cart
// if the cart stands between the two, or on the other side of the period with
// a "but" or "and" before the purchase.
func ownPeriod(sentence string, never []int) []int {
	before, after := sentence[:never[0]], sentence[never[1]:]
	if at := periodAfter.FindStringSubmatchIndex(after); at != nil {
		return []int{never[1] + at[2], never[1] + at[3]}
	}
	for _, at := range period.FindAllStringIndex(after, -1) {
		between := after[:at[0]]
		if !cart.MatchString(between) && !(jointOrVe.MatchString(between) && cart.MatchString(after[at[1]:])) {
			return []int{never[1] + at[0], never[1] + at[1]}
		}
	}
	periods := period.FindAllStringIndex(before, -1)
	if at := periodBefore.FindStringSubmatchIndex(before); at != nil {
		periods = append(periods, at[2:4])
	}
	for _, at := range periods {
		between := before[at[1]:]
		if !cart.MatchString(between) && !(joint.MatchString(between) && cart.MatchString(before[:at[0]])) {
			return at
		}
	}
	return nil
}

// foldRunes removes capitals and accents. Every character becomes one byte, so
// that a place in the result is also one in the runes. Line breaks stay.
func foldRunes(text []rune) string {
	folded := make([]byte, len(text))
	for i, r := range text {
		switch {
		case r == '’':
			r = '\''
		case unicode.IsSpace(r) && r != '\n':
			r = ' '
		case r > unicode.MaxASCII:
			r, _ = utf8.DecodeRuneInString(FoldCity(string(r)))
		}
		if r = unicode.ToLower(r); r > unicode.MaxASCII {
			r = '#'
		}
		folded[i] = byte(r)
	}
	return string(folded)
}

// Fold makes a text comparable: lower case without accents. Every character
// becomes one byte.
func Fold(text string) string { return foldRunes([]rune(text)) }
