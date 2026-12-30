package llm

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
)

// mockReader keeps track of the words of a brief that the mock has understood,
// so that it can ask about all the others.
type mockReader struct {
	audience.Reading
	runes    []rune
	known    []bool // for each word
	reported []bool
	spans    []audience.Period // of the audience
	unclear  []audience.Period // of the audience or of the offer
}

func newMockReader(campaign string) *mockReader {
	r := &mockReader{Reading: audience.ReadActions(campaign), runes: []rune(campaign)}
	r.known, r.reported = make([]bool, len(r.Words)), make([]bool, len(r.Words))
	return r
}

// read marks the words of a part as understood and returns the part.
func (r *mockReader) read(at []int) string {
	for i, w := range r.Words {
		if w.Start < at[1] && at[0] < w.End {
			r.known[i] = true
		}
	}
	return strings.TrimSpace(string(r.runes[at[0]:at[1]]))
}

// report marks the words of a part as not understood.
func (r *mockReader) report(at []int) {
	for i, w := range r.Words {
		if w.Start < at[1] && at[0] < w.End {
			r.reported[i] = true
		}
	}
}

func (r *mockReader) readName(name string) {
	expr := regexp.MustCompile(`(?:^|\W)(` + regexp.QuoteMeta(string(fold(name))) + `)`)
	for _, at := range expr.FindAllStringSubmatchIndex(string(fold(string(r.runes))), -1) {
		r.read(at[2:4])
	}
}

func (r *mockReader) inOffer(at []int) bool {
	return slices.ContainsFunc(r.Words, func(w audience.Word) bool { return w.Offer && w.Start < at[1] && at[0] < w.End })
}

// quote returns the words from one to another, with everything between them.
func (r *mockReader) quote(first, last int) string {
	return string(r.runes[r.Words[first].Start:r.Words[last].End])
}

var (
	mockUnfinished = regexp.MustCompile(`^(?:yari|tamamla|bitir|complet|finish|check)|^(?:yapma|verme|alma)(?:y[iu]|kt[ae]n)$`)
	mockCityJoint  = regexp.MustCompile(`^\s*(?:,|&|,?\s*\b(?:and|or|ve|veya|ya da|ile)\b)\s*$`)
	// Two groups of people: everyone of both, not only those who are in both.
	mockPeopleTo    = regexp.MustCompile(`^(?:[a-z']*[dt][ae]ki|[a-z]+(?:y?[ae]n|m[iu]s)|musteri|kullanici|uye|abone)l[ae]r(?:[iu]?m[iu]z)?[ae]$`)
	mockOtherPeople = regexp.MustCompile(`\b(?:and|or|plus)(?: also)?(?: to)? (?:(?:all|the|our) )?(?:people|those|customers|users|everyone|anyone)\b`)
)

func (r *mockReader) cities(folded string) []string {
	var cities []string
	var places [][]int
	for _, c := range mockCities {
		found := c.expr.FindAllStringIndex(folded, -1)
		if found == nil {
			continue
		}
		cities, places = append(cities, c.name), append(places, found...)
		for _, at := range found {
			r.read(at)
		}
	}
	slices.SortFunc(places, func(a, b []int) int { return a[0] - b[0] })
	for i := 1; i < len(places); i++ {
		between := folded[places[i-1][1]:places[i][0]]
		switch {
		case mockCityJoint.MatchString(between):
			r.read([]int{places[i-1][1], places[i][0]})
		case len(cities) > 1 && strings.Contains(between, " ") && !strings.ContainsAny(between, ".!?\n"):
			// "Ankara'da sepete ekleyip İzmir'de almayan" is not one list of cities.
			r.report(places[i])
		}
	}
	return cities
}

// alternatives finds audiences that are added up: "ekleyenlere ve alanlara".
func (r *mockReader) alternatives() []string {
	var found []string
	for i := 1; i+1 < len(r.Words); i++ {
		if word := r.Words[i].Text; word != "ve" && word != "veya" && word != "ile" && word != "da" || !mockPeopleTo.MatchString(r.Words[i-1].Text) {
			continue
		}
		for j := i + 1; j < len(r.Words) && r.Words[j].Sentence == r.Words[i].Sentence; j++ {
			if mockPeopleTo.MatchString(r.Words[j].Text) {
				if r.isCity(i-1) && r.isCity(j) {
					r.known[i] = true
					break
				}
				found = append(found, r.quote(i-1, j))
				break
			}
		}
	}
	if at := mockOtherPeople.FindStringIndex(string(fold(string(r.runes)))); at != nil && len(r.Actions) > 0 {
		found = append(found, r.read(at))
	}
	return found
}

// mockMorePeople are next to "every customer" when the brief has two groups.
var mockMorePeople = regexp.MustCompile(`\b(?:ppl|people|persons?|customers?|users?|members?|subscribers?|shoppers?|clients?|those|everyone|everybody|anyone)\b|\b(?:and|or|plus)(?: also)?(?: to| for)? $`)

// every reads "every customer" as all customers. With another group of people
// it stays unread, so that the mock asks instead of dropping one of them.
func (r *mockReader) every(folded string) bool {
	at := mockEvery.FindStringSubmatchIndex(folded)
	if at == nil || mockMorePeople.MatchString(folded[:at[2]]) || mockMorePeople.MatchString(folded[at[3]:]) {
		return false
	}
	r.read(at[2:4])
	return true
}

// mockHolidays name people but are about a day.
var mockHolidays = regexp.MustCompile(`\b(?:anneler|babalar|ogretmenler|sevgililer|kadinlar|calisanlar) gun(?:u|leri)[a-z]*|\b(?:mother|father|women|valentine|teacher)'?s'? day\b`)

// readHolidays takes them out of the text.
func (r *mockReader) readHolidays(folded string) string {
	for _, at := range mockHolidays.FindAllStringIndex(folded, -1) {
		r.read(at)
	}
	return mockHolidays.ReplaceAllStringFunc(folded, func(day string) string { return strings.Repeat("-", len(day)) })
}

func (r *mockReader) isCity(i int) bool {
	return slices.ContainsFunc(mockCities, func(c mockCity) bool { return c.expr.MatchString(r.Words[i].Text) })
}

func (r *mockReader) readPeriods() {
	for _, p := range r.Periods() {
		switch p.About {
		case audience.PeriodOfAudience:
			r.spans = append(r.spans, p)
		case audience.PeriodOfOffer:
			r.read([]int{p.Start, p.End})
		case audience.PeriodUnclear:
			r.unclear = append(r.unclear, p)
		}
	}
}

// reportPeriods finds the periods that no condition has taken up.
func (r *mockReader) reportPeriods() {
	for _, p := range r.Periods() {
		var unused []int
		all := true
		for i, w := range r.Words {
			if w.Start < p.End && p.Start < w.End {
				unused, all = append(unused, i), all && r.known[i]
			}
		}
		for _, i := range unused {
			r.reported[i] = !all
		}
	}
}

// count finds the first number of purchases. "2026'da alışveriş" has none.
func (r *mockReader) count(folded string) (count []string, at []int) {
	periods := r.Periods()
	for _, at := range mockCount.FindAllStringSubmatchIndex(folded, -1) {
		if !slices.ContainsFunc(periods, func(p audience.Period) bool { return p.Year != 0 && p.Start < at[5] && at[4] < p.End }) {
			return mockCount.FindStringSubmatch(folded[at[0]:at[1]]), at[:2]
		}
	}
	return nil, nil
}

// withinPeriod is true for a number of purchases directly next to a period, or
// if the brief has a period and it can only be about purchases.
func (r *mockReader) withinPeriod(at []int) bool {
	for _, p := range r.spans {
		between := []int{min(p.End, at[1]), max(p.Start, at[0])}
		if strings.TrimSpace(string(r.runes[between[0]:max(between[0], between[1])])) == "" {
			r.read([]int{p.Start, p.End})
			return true
		}
	}
	others := slices.ContainsFunc(r.Actions, func(a audience.Action) bool { return a.Kind != audience.Purchased })
	if len(r.spans) == 0 || others {
		return false
	}
	for _, p := range r.spans {
		r.read([]int{p.Start, p.End})
	}
	return true
}

// isNumber reports whether a purchase only says what is counted, as in "en az 3
// kez alışveriş yapan" and "bought at least 3 times".
func (r *mockReader) isNumber(a audience.Action, numbers [][]int) bool {
	start, end := r.Words[a.Words[0]].Start, r.Words[a.Words[len(a.Words)-1]].End
	return a.Kind == audience.Purchased && slices.ContainsFunc(numbers, func(at []int) bool {
		return start <= at[1]+1 && at[0] <= end+1
	})
}

// actions turns what the audience did into conditions. A number of purchases
// has been read before.
func (r *mockReader) actions(folded string, numbers [][]int) (conditions []mockCondition, noPeriod []string) {
	var vague [][]int
	for _, at := range mockVague.FindAllStringIndex(folded, -1) {
		exact := slices.ContainsFunc(r.Periods(), func(p audience.Period) bool { return p.Start < at[1] && at[0] < p.End })
		if !exact && len(r.Actions) > 0 && !(mockThis.MatchString(folded[at[0]:]) && !r.clauseHasAction(at)) {
			vague = append(vague, at)
		}
	}
	neverBought := audience.ReadNever(string(r.runes)).Ever
	if neverBought {
		zero := 0
		conditions = append(conditions, mockCondition{Type: "purchase_count", Comparison: "exactly", Count: &zero})
	}

	var needed []audience.Action // those that need a period
	for _, a := range r.Actions {
		if a.Kind == audience.NotAdded || a.Kind == audience.NotPurchased && !r.Has(audience.AddedToCart) && r.unfinished(a) {
			continue // stays unread
		}
		for _, i := range a.Words {
			r.known[i] = true
		}
		at := []int{r.Words[a.Words[0]].Start, r.Words[a.Words[len(a.Words)-1]].End}
		one := 1
		switch {
		case neverBought && a.Kind == audience.NotPurchased, r.isNumber(a, numbers):
		case a.Kind == audience.Purchased && r.everBefore(folded, at):
			conditions = append(conditions, mockCondition{Type: "purchase_count", Comparison: "at_least", Count: &one})
		case slices.ContainsFunc(needed, func(b audience.Action) bool { return a.Kind == b.Kind }) && len(r.spans) < 2:
		default:
			needed = append(needed, a)
		}
	}

	for _, at := range vague {
		noPeriod = append(noPeriod, r.read(at))
	}
	switch {
	case len(needed) == 0 || len(vague) > 0:
		return conditions, noPeriod
	case len(r.spans) == 0:
		for _, a := range needed {
			quote := r.quote(a.Words[0], a.Words[len(a.Words)-1])
			if !slices.Contains(noPeriod, quote) {
				noPeriod = append(noPeriod, quote)
			}
		}
		for _, p := range r.unclear {
			noPeriod = append(noPeriod, r.read([]int{p.Start, p.End}))
		}
		return conditions, noPeriod
	case len(r.spans) > 1 && !r.inTurns(needed):
		return conditions, noPeriod // the periods stay unread
	}
	for i, a := range needed {
		p := r.spans[0]
		if len(r.spans) > 1 {
			p = r.spans[i]
		}
		conditions = append(conditions, mockCondition{Type: a.Kind, Period: r.read([]int{p.Start, p.End}), Days: p.Days})
	}
	return conditions, noPeriod
}

// unfinished is for "did not complete the order": these people had begun, so
// without a word about the cart they are more than people who bought nothing.
func (r *mockReader) unfinished(a audience.Action) bool {
	return slices.ContainsFunc(a.Words, func(i int) bool {
		return mockUnfinished.MatchString(r.Words[i].Text)
	})
}

// inTurns reports whether each action has its own period, always before or
// always after it.
func (r *mockReader) inTurns(needed []audience.Action) bool {
	if len(needed) != len(r.spans) {
		return false
	}
	before := r.spans[0].Start < r.Words[needed[0].Words[0]].Start
	for i, a := range needed {
		start := r.Words[a.Words[0]].Start
		if before != (r.spans[i].Start < start) ||
			before && i > 0 && r.spans[i].Start < r.Words[needed[i-1].Words[0]].Start ||
			!before && i+1 < len(needed) && r.spans[i].Start > r.Words[needed[i+1].Words[0]].Start {
			return false
		}
	}
	return true
}

func (r *mockReader) clauseHasAction(at []int) bool {
	for _, a := range r.Actions {
		for _, w := range r.Words {
			if w.Start < at[1] && at[0] < w.End && w.Clause == r.Words[a.Words[0]].Clause {
				return true
			}
		}
	}
	return false
}

// everBefore looks for "daha önce" or "before" next to a purchase.
func (r *mockReader) everBefore(folded string, purchase []int) bool {
	for _, at := range mockEver.FindAllStringIndex(folded, -1) {
		between := folded[min(at[1], purchase[1]):max(at[0], purchase[0])]
		if len(strings.Fields(between)) > 2 || strings.ContainsAny(between, "0123456789,.;") {
			continue
		}
		r.read(at)
		return true
	}
	return false
}
