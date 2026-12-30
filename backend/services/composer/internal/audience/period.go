package audience

import (
	"regexp"
	"strconv"
	"strings"
)

// What a period in a brief is about.
const (
	PeriodOfAudience = "audience"
	PeriodOfOffer    = "offer"
	// PeriodUnclear can be about the audience or about the offer.
	PeriodUnclear = "unclear"
	// PeriodUnsupported does not reach until now, or has no exact start.
	PeriodUnsupported = "unsupported"
)

// Period is a number of days, weeks, months or years in a brief. "30 gün" and
// "30 days" mean the last 30 days if they are about the audience.
type Period struct {
	Start, End int // in characters
	Days       int
	About      string
}

var (
	periodNumbers = map[string]int{
		"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "ten": 10, "fifteen": 15, "twenty": 20,
		"thirty": 30, "sixty": 60, "ninety": 90,
		"bir": 1, "iki": 2, "uc": 3, "dort": 4, "bes": 5, "alti": 6, "yedi": 7, "on": 10, "on bes": 15, "yirmi": 20, "otuz": 30, "altmis": 60, "doksan": 90,
	}
	periodUnits = map[string]int{"day": 1, "gun": 1, "week": 7, "hafta": 7, "month": 30, "ay": 30, "year": 365, "yil": 365}

	anyPeriod = regexp.MustCompile(`(?:^|[^\w.,'{-])((?:(?:in|during|within|for|over) )?(?:the )?` +
		`(?:(last|past|previous|son|gecen|gectigimiz) ?)?` +
		`(\d{1,4}|on bes|[a-z]+)[ -]?(day|week|month|year|gun|hafta|ay|yil)` +
		`(s|d[iu]r|luk|lik|[iu]n|[dt][ae](?:ki)?|[dt][ae]n|[iu]|l[ae]r[iu]n[dt][ae])?( icinde| icerisinde| boyunca| icin| zarfinda| suresince)?)(?:$|[^\w-])`)
	notUntilNow     = regexp.MustCompile(`^ ?(?:once|ago|oncesi|onceki|or more|or longer|veya daha|ve daha|ve uzeri|uzeri|ustu|fazla|uzun|az|asan|gecmis|sonra|and older|earlier)`)
	boundBefore     = regexp.MustCompile(`(?:more than|less than|at least|at most|over|under|older than|en az|en fazla|en cok) $`)
	offerAfter      = regexp.MustCompile(`^(?: \w+)? ?(?:gecerli|valid|iade|return|kargo|teslim|deliver|garanti|warranty|taksit|deneme|trial|sure[cn]|suruyor|kaldi|remaining|to go|ucretsiz|kosulsuz|degisim|money|refund|guarantee)|^ (?:left|only|long)\b`)
	offerBefore     = regexp.MustCompile(`(?:valid|good|runs?|lasts?|open|next|coming|only|gecerlilik suresi|onumuzdeki|gelecek|kampanya(?:nin|mizin)? (?:bitmesine|bitimine)|bitmesine) $`)
	wordOfOffer     = whole(`\{\{.*|(?:indirim|kupon|kampanya|firsat|teklif|hediye)[a-z]*|off|discounts?|coupons?|offers?|sale|deals?|gift|gonder|send|offer|give`)
	wordOfAudience  = whole(`(?:musteri|kullanici|uye|kisi|abone|sepet|alisveris|siparis|urun|satin)[a-z]*|hic|hicbir|` + opener.String() + `|(?:bought|buy|order(?:ed)?|purchase[ds]?|cart|basket|add(?:ed)?|anything|something|nothing|never|shopped)|[a-z]{2,}(?:y?[ae]n(?:l[ae]r[a-z]*)|m[aeiu]y[ae]n|y[ae]n)|` + mainCities + `[a-z']*`)
	fillerOfPeriods = whole(`ve|de|da|the|to|and|ile|icin|olan`)
)

// The cities next to a period, to tell what it is about.
const mainCities = `(?:istanbul|ankara|izmir|bursa|antalya|adana|konya|gaziantep|kayseri|eskisehir|trabzon|samsun|mersin|diyarbakir)`

// Periods returns every exact period, in order, and what it is about.
func (r Reading) Periods() []Period {
	var found []Period
	text := strings.ReplaceAll(r.text, "\n", " ")
	for from := 0; from < len(text); {
		at := anyPeriod.FindStringSubmatchIndex(text[from:])
		if at == nil {
			break
		}
		for i := range at {
			if at[i] >= 0 {
				at[i] += from
			}
		}
		group := func(i int) string {
			if at[2*i] < 0 {
				return ""
			}
			return text[at[2*i]:at[2*i+1]]
		}
		number, err := strconv.Atoi(group(3))
		if err != nil {
			number = periodNumbers[group(3)]
		}
		if number == 0 {
			from = at[2] + max(1, strings.IndexByte(text[at[2]:at[3]]+" ", ' '))
			continue
		}
		p := Period{Start: at[2], End: at[3], Days: number * periodUnits[group(4)]}
		p.About = r.about(p, text, group(2) != "", group(5), group(6))
		if p.About == PeriodUnsupported {
			p.End += len(strings.TrimRight(notUntilNow.FindString(text[p.End:]), " "))
		}
		found = append(found, p)
		from = at[3]
	}
	return found
}

// about looks at the words on both sides of a period.
func (r Reading) about(p Period, text string, last bool, ending, after string) string {
	since := ending == "dir" || ending == "dur" || ending == "tir" // "30 gündür"
	switch {
	case offerAfter.MatchString(text[p.End:]), offerBefore.MatchString(text[:p.Start]), ending == "luk", ending == "lik":
		return PeriodOfOffer
	case notUntilNow.MatchString(text[p.End:]), !last && boundBefore.MatchString(text[:p.Start]), !last && strings.HasPrefix(text[p.Start:], "over "):
		return PeriodUnsupported
	case strings.HasSuffix(ending, "n") && len(ending) == 3 && !strings.HasPrefix(text[p.End:], " beri"): // "30 günden"
		return PeriodUnsupported
	}

	audienceBefore, offerBefore := r.neighbour(p.Start, -1)
	audienceAfter, offerAfter := r.neighbour(p.End, 1)
	inOwnPhrase := after == " icinde" || after == " icerisinde" || strings.HasPrefix(ending, "d") || strings.HasPrefix(ending, "t")
	ofAudience, ofOffer := audienceBefore || audienceAfter, offerBefore || offerAfter
	english := strings.HasPrefix(text[p.Start:], "in ") || strings.HasPrefix(text[p.Start:], "within ")
	switch {
	case len(r.Actions) == 0 && ofOffer:
		return PeriodOfOffer // no condition needs a period
	case (last || since) && (ofAudience || !ofOffer):
		return PeriodOfAudience
	case ofAudience && !ofOffer, audienceAfter && inOwnPhrase, audienceBefore && english:
		return PeriodOfAudience
	case ofOffer && !ofAudience && !last:
		return PeriodOfOffer
	}
	return PeriodUnclear
}

// neighbour says what the next word in the same clause is about.
func (r Reading) neighbour(position, step int) (ofAudience, ofOffer bool) {
	i := 0
	for i < len(r.Words) && r.Words[i].Start < position {
		i++
	}
	if step < 0 {
		i--
	}
	if i < 0 || i >= len(r.Words) {
		return false, false
	}
	// A comma or full stop between the period and the word separates them.
	between := r.text[min(position, r.Words[i].End):max(position, r.Words[i].Start)]
	if strings.Trim(between, " ") != "" {
		return false, false
	}
	for clause := r.Words[i].Clause; i >= 0 && i < len(r.Words) && r.Words[i].Clause == clause; i += step {
		word := r.Words[i]
		if fillerOfPeriods.MatchString(word.Text) {
			continue
		}
		if word.Offer {
			return false, true
		}
		return wordOfAudience.MatchString(word.Text), wordOfOffer.MatchString(word.Text)
	}
	return false, false
}

// About tells what a period quoted from a brief is about. The reading has to be
// of the same text. It returns "" if the reading knows no such period.
func (r Reading) About(quote string) string {
	folded, about := foldRunes([]rune(quote)), ""
	if folded == "" {
		return ""
	}
	periods := r.Periods()
	for from := 0; ; {
		at := strings.Index(r.text[from:], folded)
		if at < 0 {
			return about
		}
		start, end := from+at, from+at+len(folded)
		for _, p := range periods {
			if p.Start < end && start < p.End {
				if about = p.About; about == PeriodOfAudience {
					return about
				}
			}
		}
		from = end
	}
}
