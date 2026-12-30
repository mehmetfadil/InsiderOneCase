package audience

import (
	"regexp"
	"strings"
)

var (
	sentenceEnd = regexp.MustCompile(`[.!?\n]+`)
	// "never bought", "hiç alışveriş yapmayan" and so on, without accents.
	neverBought = regexp.MustCompile(`\bnever (?:\w+ )?(?:bought|buy|purchased?|ordered?|shopped|made a purchase)\b|\bever (?:buying|purchasing|ordering)\b|` +
		`\b(?:hic|daha once)(?: \w+){0,3} (?:(?:alisveris|siparis) (?:yapma|verme)|satin alma(?:yan|di|mis|yip))`)
	period = regexp.MustCompile(`\b(?:last|past|previous|this|since|son|gecen|gectigimiz|onceki|bu) (?:\w+ )?(?:day|week|month|year|gun|hafta|ay|yil)[a-z]*`)
	cart   = regexp.MustCompile(`\b(?:sepet|cart|basket)`)
	// Words that begin another part of a sentence.
	joint = regexp.MustCompile(`\b(?:but|and|without|who|that|yet|ama|fakat|ancak|ve)\b`)
)

// NeverBought reports whether a brief says "never" or "hiç" about purchases
// without a period of their own. That means no purchase ever, even if the brief
// has a period for something else: "added to cart in the last 30 days but never
// bought anything". In "son 30 günde hiç alışveriş yapmayanlar" the period
// belongs to the purchases.
func NeverBought(brief string) bool {
	for _, sentence := range sentenceEnd.Split(FoldCity(strings.Join(strings.Fields(brief), " ")), -1) {
		for _, never := range neverBought.FindAllStringIndex(sentence, -1) {
			own := false
			for _, at := range period.FindAllStringIndex(sentence, -1) {
				if at[0] >= never[1] {
					between := sentence[never[1]:at[0]]
					own = own || !joint.MatchString(between) && !cart.MatchString(between)
				} else if at[1] <= never[0] {
					between := sentence[at[1]:never[0]]
					comma := strings.Contains(between, ",") && cart.MatchString(sentence[:at[0]])
					own = own || !joint.MatchString(between) && !cart.MatchString(between) && !comma
				}
			}
			if !own {
				return true
			}
		}
	}
	return false
}
