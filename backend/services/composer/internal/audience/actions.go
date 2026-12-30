package audience

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Word is a word or number of a brief, without capitals and accents.
type Word struct {
	Text       string
	Start, End int // in characters
	// Words between two commas, colons and so on have the same Clause.
	Sentence, Clause int
	// Offer is set in a phrase about the offer or the messages that only sounds
	// like a condition, such as "alışverişini tamamla" or "on orders over 500 TL".
	Offer bool
}

// NotAdded is the kind of an action that no condition can express: people who
// added nothing to the cart.
const NotAdded = "not_added_to_cart"

// Action is a place where a brief says what its audience did or did not do.
type Action struct {
	Kind  string // AddedToCart, Purchased, NotPurchased or NotAdded
	Words []int  // the words that say it, as indexes. Other words can stand between them.
}

// Reading is what the backend can tell about a brief without a model.
type Reading struct {
	Words   []Word
	Actions []Action
	text    string
	brief   []rune
}

// Turkish endings of a verb that say something about people: "-an", "-anlara",
// "-mış", "-dı", "-ıp", and the same with a negation. Not "-dın" or "-in",
// which speak to the reader of the message.
const (
	did    = `(?:y?[ae]n(?:l[ae]r[a-z]*|[ae]|[iu]n)?|m[iu]s(?:l[ae]r[a-z]*)?|[dt][iu](?:l[ae]r)?|y?[iu]p)`
	didNot = `(?:m[aeiu]y[ae]n(?:l[ae]r[a-z]*|[ae]|[iu]n)?|m[ae]m[iu]s(?:l[ae]r[a-z]*)?|m[ae]d[iu](?:l[ae]r)?|m[ae]y[iu]p|m[ae]d[ae]n|m[iu]yor(?:l[ae]r)?)`
	// Cases of "alışveriş" and "sipariş" that a discount applies to.
	onIt = `(?:l[ae]r)?(?:[iu]?n?[iu]?z?|[iu]m[iu]z|s?[iu]n)?(?:[dt][ae](?:ki)?|n?[ae]|l[ae])`
)

func whole(expr string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + expr + `)$`) }

var (
	wordExpr = regexp.MustCompile(`\{\{\w+\}\}(?:'?[a-z]+)?|\d+(?:[.,]\d+)+|[a-z0-9#]+(?:['-][a-z0-9#]+)*|\S|\n`)

	// The offer and the messages, not the audience.
	offerPhrase = regexp.MustCompile(`\b(?:alisveris|siparis|odeme|sepet)[a-z]*(?: hemen| simdi)? (?:tamamla|bitir|onayla|don)(?:y[iu]n(?:iz)?|[iu]n(?:iz)?|s[iu]n(?:l[ae]r)?|m[ae]y[iae]|m[ae]l[ae]r[iu]n[a-z]*|m[ae]k|m[ae]s[iu][a-z]*)?\b|` +
		`\b(?:alisveris|siparis)[a-z]* (?:yaps[iu]n(?:l[ae]r)?|versin(?:ler)?|yap[iu]n(?:[iu]z)?|verin(?:iz)?|yapmaya|vermeye|devam|davet)\b|` +
		`\bsepet[a-z]*(?: \w+){0,3} (?:sizi|seni) (?:bekli?yor|bekler)\b|\bsepet[a-z]*(?: \w+){0,2} (?:bekliyor|bekledigini)\b|\bsepette (?:(?:ek|ekstra|net|aninda) )?\{\{\w+\}\}|` +
		`\{\{amount_\d+\}\}(?:'?[a-z]+)? (?:ve )?(?:uzeri|ustu|uzerinde|ustunde|uzerindeki)(?: (?:tum|butun|her))? (?:alisveris|siparis|sepet)` + onIt + `\b|` +
		`\b(?:ilk|sonraki|gelecek|yeni|her|tum|butun) (?:alisveris|siparis)` + onIt + `\b|\b(?:alisveris|siparis)(?:l[ae]r[iu]?n?[iu]?z?|[iu]n[iu]z)(?:[dt][ae]|n?[ae])\b|` +
		`\b\d+ (?:urun )?al(?:[ae]n[ae]|[iu]n)?,? \d+ (?:urun )?(?:ode|bedava|hediye)[a-z]*|` +
		`\bbuy (?:\d+|one|two|three),? (?:and )?(?:get|pay)(?: (?:for )?(?:\d+|one|two))?\b|` +
		`\b(?:on|off|for)(?: (?:your|their|the|any|all|every|each|a|an))?(?: (?:next|first|new))? (?:orders?|purchases?)(?: (?:over|above|of|from) \{\{amount_\d+\}\})?|` +
		`\b(?:complete|finish|place)(?: (?:your|their|the|an))? (?:orders?|purchases?|checkout)\b|\byour (?:cart|basket|order)\b|\b(?:shipping|delivery) (?:over|above) \{\{amount_\d+\}\}|` +
		`\bbuy (?:now|today|again)\b`)

	cartWord  = regexp.MustCompile(`^sepet`)
	intoCart  = whole(`sepet(?:l[ae]r)?(?:[iu]?n?[iu]?z?|s?[iu]n)?[ae]`)
	putIn     = whole(`(?:ekle|at|koy|doldur|beklet|tut)` + did)
	putNothin = whole(`(?:ekle|at|koy|doldur)` + didNot)
	left      = whole(`(?:birak|unut)` + did + `|ed(?:en|ip)[a-z]*|et(?:mis|ti)[a-z]*`)
	gaveUp    = whole(`(?:birak|unut|vazgec|cik|ayril|gid|kac)` + did)
	isIn      = whole(`(?:ol|bulun|kal|dur|bekle)(?:y?[ae]n(?:l[ae]r[a-z]*|[ae])?|up|[iu]p)|dolu|var`)
	isNotIn   = whole(`(?:ol|bulun)` + didNot + `|yok|bos`)
	added     = whole(`(?:ekle)` + did)

	purchase     = whole(`(?:alisveris|siparis|odeme)[a-z]{0,6}|alim[a-z]?|alma|satinalma|satinalim`)
	doneIt       = whole(`(?:yap|ver|tamamla|bitir|gerceklestir|olustur|ol|bulun)` + did + `|ed(?:en|ip)[a-z]*|et(?:mis|ti)[a-z]*`)
	notDone      = whole(`(?:yap|ver|et|tamamla|bitir|gerceklestir|olustur|ol|bulun|gec)` + didNot + `|yok`)
	notWanted    = whole(`(?:yapma|verme|alma|tamamla)(?:y[iu]|k|kt[ae]n)`)
	shortNotDone = whole(`(?:yap|ver)` + didNot)
	inBetween    = whole(`hic|hicbir|bir|sey|henuz|hala|de|da|bile|islemi|islemini`)
	tookIt       = whole(`al(?:[ae]n(?:lar[a-z]*|a)?|mis(?:lar[a-z]*)?|di(?:lar)?|ip)`)
	tookPeople   = whole(`alanlar[a-z]*`)
	tookNothing  = whole(`al` + didNot)
	bought       = whole(`satinal` + did)
	notBought    = whole(`satinal` + didNot)
	something    = whole(`urun[a-z]*|sey[a-z]*`)
	// "Mesaj almayanlar" are not people who bought nothing.
	notForSale = whole(`(?:mesaj|sms|mail|e-?mail|e-?posta|haber|indirim|kupon|hediye|teklif|kod|bulten|bildirim|izin|onay|davet|bilgi|fiyat|destek|hizmet|puan|teslim|kargo|yer|iade)[a-z]*|\d+|\{\{.*`)

	cartNoun  = whole(`carts?|baskets?`)
	cartVerb  = whole(`add(?:ed|ing|s)?|put|left|leave|leaving|abandon(?:ed|ing|s)?|placed|kept|fill(?:ed)?|ha(?:ve|s|d|ving)|with|full`)
	leftVerb  = whole(`left|leave|leaving|abandon(?:ed|ing|s)?`)
	inCart    = whole(`something|anything|items?|products?|things?|a|an|the|any|some|full|their|still|in|on|one|or|more|stuff|goods|abandoned|unpaid|filled|full`)
	goods     = whole(`items?|products?|things?`)
	negation  = whole(`not|never|without|no|(?:did|do|does|have|has|had)n'?t`)
	opener    = whole(`who|ppl|whose|that|people|persons?|customers?|users?|members?|subscribers?|shoppers?|clients?|those|anyone|anybody|everyone|everybody|folks`)
	otherOnes = whole(`they|you|your|we|our|us|them|it|about|of|what`)

	noPurchase = regexp.MustCompile(`(?:\b(?:not|never)|\b(?:did|do|does|have|has|had)n'?t)(?: (?:yet|ever|even|actually|then|have|end up))?` +
		` (?:buy|bought|buying|purchas(?:e|ed|ing)|order(?:ed|ing)?|shop(?:ped|ping)?|check(?:ed)? ?out|pa(?:y|id)|(?:complete|finish|ma[kd]e|place)d?(?: (?:a|an|any|the|their))? (?:orders?|purchases?|payments?|checkout))\b|` +
		`\bwithout (?:ever )?(?:(?:actually )?(?:buying|purchasing|ordering|paying|checking out)|(?:(?:completing|finishing|making|placing) )?(?:a|an|any|the|their)? ?(?:orders?|purchases?|checkout))\b|` +
		`\bno (?:purchases?|orders?)\b|\b(?:bought|purchased|ordered) nothing\b|\bnon-?buyers\b|\babandoners\b`)
	aPurchase = regexp.MustCompile(`\b(?:bought|purchased|ordered|shopped|(?:made|placed) (?:a|an|any) (?:purchase|order))\b`)
)

// ReadActions finds what a brief says about the cart and the purchases of its
// audience. It knows the common forms only: a place it does not find is not
// proof that there is none.
func ReadActions(brief string) Reading {
	runes := []rune(brief)
	r := Reading{text: foldRunes(runes), brief: runes}
	r.readWords(runes)
	used := map[int]bool{}
	add := func(kind string, words ...int) {
		r.Actions = append(r.Actions, Action{kind, words})
		for _, i := range words {
			used[i] = true
		}
	}
	for i := range r.Words {
		if !r.Words[i].Offer && cartWord.MatchString(r.Words[i].Text) {
			r.readTurkishCart(i, add)
		}
		if !r.Words[i].Offer && cartNoun.MatchString(r.Words[i].Text) {
			r.readEnglishCart(i, add)
		}
	}
	for i := range r.Words {
		if !used[i] && !r.Words[i].Offer {
			r.readTurkishPurchase(i, used, add)
		}
	}
	r.readEnglishPurchases(used, add)
	slices.SortStableFunc(r.Actions, func(a, b Action) int { return a.Words[0] - b.Words[0] })
	return r
}

// Has reports whether the audience of a brief is described by one of the kinds.
func (r Reading) Has(kinds ...string) bool {
	return slices.ContainsFunc(r.Actions, func(a Action) bool { return slices.Contains(kinds, a.Kind) })
}

func (r *Reading) readWords(runes []rune) {
	text := strings.ReplaceAll(r.text, "\n", " ")
	overlap := func(a, b []int) bool { return a[0] < b[1] && b[0] < a[1] }
	// "Complete their order" is an offer, but not in "did not complete their order".
	negated := noPurchase.FindAllStringIndex(text, -1)
	offers := slices.DeleteFunc(offerPhrase.FindAllStringIndex(text, -1), func(offer []int) bool {
		return slices.ContainsFunc(negated, func(at []int) bool { return overlap(offer, at) })
	})
	sentence, clause := 0, 0
	for _, at := range wordExpr.FindAllStringIndex(r.text, -1) {
		text = r.text[at[0]:at[1]]
		if strings.Trim(text, "#") == "" && !slices.ContainsFunc(runes[at[0]:at[1]], unicode.IsLetter) {
			text = "," // a dash, an emoji and so on
		}
		switch text {
		case ".", "!", "?", ";", "\n":
			sentence++
			clause++
			continue
		case ",", ":", "(", ")", "-", "/", "\"", "*", "+", "&", "'":
			clause++
			continue
		}
		inOffer := slices.ContainsFunc(offers, func(offer []int) bool { return overlap(offer, at) })
		r.Words = append(r.Words, Word{text, at[0], at[1], sentence, clause, inOffer})
	}
}

// at returns "" outside of the clause of the word i.
func (r *Reading) at(i, from int) string {
	if i < 0 || i >= len(r.Words) || r.Words[i].Clause != r.Words[from].Clause || r.Words[i].Offer {
		return ""
	}
	return r.Words[i].Text
}

func (r *Reading) readTurkishCart(i int, add func(string, ...int)) {
	into := intoCart.MatchString(r.Words[i].Text)
	for j := i + 1; j <= i+7; j++ {
		word, next := r.at(j, i), r.at(j+1, i)
		took := tookIt.MatchString(word) || tookNothing.MatchString(word)
		switch {
		case word == "":
			j = i + 7
		case putNothin.MatchString(word), isNotIn.MatchString(word), into && tookNothing.MatchString(word) && j <= i+2:
			add(NotAdded, i, j)
			return
		case left.MatchString(word):
			// "Sepetini terk eden" left without buying.
			words := []int{i, j}
			if r.at(j-1, i) == "terk" {
				words = []int{i, j - 1, j}
			}
			add(AddedToCart, words...)
			add(NotPurchased, words...)
			return
		case putIn.MatchString(word), into && tookIt.MatchString(word):
			add(AddedToCart, i, j)
			for next = r.at(j+1, i); next == "ve" || next == "ama" || next == "sonra" || next == "terk"; next = r.at(j+1, i) {
				j++
			}
			if gaveUp.MatchString(next) || r.at(j, i) == "terk" && left.MatchString(next) {
				add(NotPurchased, j+1)
			}
			return
		case isIn.MatchString(word):
			// "Sepetinde bekleyen ürünler" is about products.
			if !something.MatchString(next) {
				add(AddedToCart, i, j)
			}
			return
		case took, purchase.MatchString(word) && !into, word == "satin", notDone.MatchString(word):
			// "Sepetindeki ürünü almayan": the purchase is read by itself.
			for k := j; k <= j+3; k++ {
				if tookNothing.MatchString(r.at(k, i)) || notDone.MatchString(r.at(k, i)) {
					add(AddedToCart, i)
					if notDone.MatchString(r.at(k, i)) && k == j {
						add(NotPurchased, k)
					}
					return
				}
			}
			return
		}
	}
	for j := i - 1; j >= i-4; j-- {
		if added.MatchString(r.at(j, i)) {
			add(AddedToCart, j, i)
			return
		}
	}
}

func (r *Reading) readTurkishPurchase(i int, used map[int]bool, add func(string, ...int)) {
	word, before := r.Words[i].Text, r.at(i-1, i)
	switch {
	case bought.MatchString(word):
		add(Purchased, i)
	case shortNotDone.MatchString(word) && r.purchaseBefore(i):
		add(NotPurchased, i)
	case notBought.MatchString(word):
		add(NotPurchased, i)
	case word == "satin" && tookIt.MatchString(r.at(i+1, i)):
		add(Purchased, i, i+1)
	case word == "satin" && tookNothing.MatchString(r.at(i+1, i)):
		add(NotPurchased, r.withLeaving([]int{i, i + 1})...)
	case tookNothing.MatchString(word) && !notForSale.MatchString(before):
		add(NotPurchased, r.withLeaving([]int{i})...)
	case (tookPeople.MatchString(word) && !notForSale.MatchString(before) || tookIt.MatchString(word) && something.MatchString(before)) &&
		!notForSale.MatchString(r.at(i-2, i)):
		add(Purchased, i)
	case (word == "alma" || strings.HasPrefix(word, "alim")) && before != "satin":
	case notWanted.MatchString(word) && word != "tamamlak":
		words := []int{i}
		if before == "satin" || purchase.MatchString(before) {
			words = []int{i - 1, i}
		}
		if next := r.at(i+1, i); gaveUp.MatchString(next) || next == "istemeyen" || strings.HasPrefix(next, "istemeyenler") {
			add(NotPurchased, append(words, i+1)...)
		}
	case purchase.MatchString(word):
		words := []int{i}
		if before == "satin" {
			words = []int{i - 1, i}
		}
		j := i + 1
		for ; j <= i+3 && inBetween.MatchString(r.at(j, i)); j++ {
			words = append(words, j)
		}
		switch next := r.at(j, i); {
		case used[j]:
		case notDone.MatchString(next):
			add(NotPurchased, r.withLeaving(append(words, j))...)
		case strings.HasPrefix(next, "yari") && gaveUp.MatchString(r.at(j+1, i)):
			add(NotPurchased, append(words, j, j+1)...)
		case doneIt.MatchString(next):
			add(Purchased, append(words, j)...)
		}
	}
}

// withLeaving adds the verb of "almadan çıkan".
func (r *Reading) withLeaving(words []int) []int {
	last := words[len(words)-1]
	word := r.Words[last].Text
	if (strings.HasSuffix(word, "madan") || strings.HasSuffix(word, "meden")) && gaveUp.MatchString(r.at(last+1, last)) {
		return append(words, last+1)
	}
	return words
}

// purchaseBefore is for the second half of "alışveriş yapmış ama son 30 günde yapmamış".
func (r *Reading) purchaseBefore(i int) bool {
	return slices.ContainsFunc(r.Actions, func(a Action) bool {
		return a.Kind == Purchased && a.Words[0] < i && r.Words[a.Words[0]].Sentence == r.Words[i].Sentence
	}) && !purchase.MatchString(r.at(i-1, i))
}

// aboutPeople reports whether an English action belongs to the audience: "people
// who left", not "tell people what they left".
func (r *Reading) aboutPeople(i int) bool {
	for j := i - 1; j >= 0 && r.Words[j].Sentence == r.Words[i].Sentence; j-- {
		switch word := r.Words[j].Text; {
		case opener.MatchString(word):
			return true
		case otherOnes.MatchString(word):
			return false
		}
	}
	return false
}

func (r *Reading) readEnglishCart(i int, add func(string, ...int)) {
	if next := r.at(i+1, i); next == "abandoners" {
		add(AddedToCart, i, i+1)
		add(NotPurchased, i, i+1)
		return
	}
	for j := i - 1; j >= i-8 && r.at(j, i) != ""; j-- {
		word := r.at(j, i)
		if !cartVerb.MatchString(word) {
			continue
		}
		if word == "with" || word == "full" || strings.HasPrefix(word, "ha") {
			for k := j + 1; k < i; k++ {
				if !inCart.MatchString(r.at(k, i)) {
					return
				}
			}
		}
		abandoned := leftVerb.MatchString(word)
		// "The items left in the cart" are not people.
		if !r.aboutPeople(j) || goods.MatchString(r.at(j-1, i)) {
			return
		}
		words := []int{j, i}
		if before := r.at(j-1, i); before == "with" || before == "have" || before == "has" {
			words = []int{j - 1, j, i}
		}
		if negation.MatchString(r.at(words[0]-1, i)) {
			add(NotAdded, append([]int{words[0] - 1}, words...)...)
			return
		}
		for k := j + 1; k < i && !abandoned; k++ {
			if negation.MatchString(r.at(k, i)) || r.at(k, i) == "nothing" {
				add(NotAdded, j, k, i)
				return
			}
		}
		add(AddedToCart, words...)
		if abandoned {
			add(NotPurchased, words...)
		}
		return
	}
}

func (r *Reading) readEnglishPurchases(used map[int]bool, add func(string, ...int)) {
	text := strings.ReplaceAll(r.text, "\n", " ")
	for _, search := range []struct {
		kind string
		expr *regexp.Regexp
	}{{NotPurchased, noPurchase}, {Purchased, aPurchase}} {
		for _, at := range search.expr.FindAllStringIndex(text, -1) {
			var words []int
			for i, w := range r.Words {
				if w.Start < at[1] && at[0] < w.End && !w.Offer && !used[i] {
					words = append(words, i)
				}
			}
			if words != nil && (r.aboutPeople(words[0]) || strings.HasPrefix(text[at[0]:], "non")) {
				add(search.kind, words...)
			}
		}
	}
}
