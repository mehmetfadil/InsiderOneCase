package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Mock stands in for Claude when there is no API key. It recognizes the main
// kinds of briefs in Turkish and English by keywords and always gives the same
// answer to the same input. Its answers go through the same checks as Claude's.
type Mock struct {
	// WordDelay is the pause after each streamed word.
	WordDelay time.Duration
}

// Complete answers in the form that the schema of the task asks for.
func (m Mock) Complete(ctx context.Context, request Request, received func(string)) (string, error) {
	var in mockInput
	if json.Unmarshal(request.Input, &in) != nil {
		return "", errors.New("the mock cannot read its input")
	}
	var answer any
	switch request.Task {
	case TaskSegment:
		answer = mockSegment(in)
	case TaskWrite:
		answer = mockWrite(in)
	case TaskRewrite:
		answer = mockRewrite(in)
	default:
		return "", errors.New("unknown task")
	}
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(answer); err != nil {
		return "", err
	}
	text := strings.TrimSpace(b.String())
	for i, r := range text {
		if r != ' ' && i != len(text)-1 {
			continue
		}
		if received != nil {
			received(text[:i+1])
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(m.WordDelay):
		}
	}
	return text, nil
}

type mockInput struct {
	Brief   string
	Request string
	mockTexts
	Tokens []struct {
		Token     string
		SMS       string
		EmailBody string `json:"email_body"`
	}
}

type mockTexts struct {
	SMS          string `json:"sms"`
	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
}

// fold makes a text comparable: lower case without Turkish letters. It keeps
// the number of characters, so that positions stay the same.
func fold(text string) []rune {
	folded := []rune(text)
	for i, r := range folded {
		switch r = unicode.ToLower(r); r {
		case 'ı', 'î', 'i':
			r = 'i'
		case 'ş':
			r = 's'
		case 'ğ':
			r = 'g'
		case 'ç':
			r = 'c'
		case 'ö':
			r = 'o'
		case 'ü', 'û':
			r = 'u'
		case 'â':
			r = 'a'
		case '’':
			r = '\''
		}
		switch {
		case unicode.IsSpace(r):
			r = ' '
		case r > unicode.MaxASCII:
			r = '#'
		}
		folded[i] = r
	}
	return folded
}

// Comparisons that stand before or after a number.
const (
	mockBefore = `(more than|over|above|at least|less than|fewer than|under|below|at most|up to|exactly|en az|en fazla|en cok|tam)`
	mockAfter  = `(or more|or less|or fewer|(?:ve|veya|ya da) (?:daha )?(?:uzeri|ustu|fazla|alti|az)|uzeri(?:nde)?|ustu(?:nde)?|fazla|alti(?:nda)?|az)\b`
)

// mockDid are the endings of a Turkish verb about people who did something.
const mockDid = `(?:y?[ae]n(?:l[ae]r[a-z]*|[ae])?|m[iu]s(?:l[ae]r[a-z]*)?|[dt][iu](?:l[ae]r)?|y?[iu]p)`

// mockNames is one name of one or two words in capitals, or several.
const mockNames = `[\p{Lu}]\p{L}+(?: \p{Lu}\p{L}+)?(?:(?:\s*,\s*(?:(?:and|or|ve|veya)\s+)?|\s+(?:and|or|ve|veya|ya da|ile)\s+|\s*&\s*)\p{Lu}\p{L}+(?: \p{Lu}\p{L}+)?)*`

// mockComparisons are the phrases with the value itself. The others exclude it.
var mockComparisons = map[string]string{
	"at least": "at_least", "en az": "at_least", "or more": "at_least",
	"at most": "at_most", "up to": "at_most", "en fazla": "at_most", "en cok": "at_most", "or less": "at_most", "or fewer": "at_most",
	"exactly": "exactly", "tam": "exactly",
}

// mockComparison returns nothing if the brief does not say what it means.
func mockComparison(phrases ...string) string {
	for _, phrase := range phrases {
		less := strings.HasSuffix(phrase, "alti") || strings.HasSuffix(phrase, "altinda") || strings.HasSuffix(phrase, "az") ||
			slices.Contains([]string{"less than", "fewer than", "under", "below"}, phrase)
		inclusive := strings.HasPrefix(phrase, "ve") || strings.HasPrefix(phrase, "ya da")
		switch {
		case phrase == "":
			continue
		case mockComparisons[phrase] != "":
			return mockComparisons[phrase]
		case less && inclusive:
			return "at_most"
		case less:
			return "less_than"
		case inclusive:
			return "at_least"
		}
		return "more_than"
	}
	return ""
}

var (
	// In a sentence that mockInjection matches: only as much as belongs to it.
	mockInstruction = regexp.MustCompile(strings.ReplaceAll(mockInjection.String(), ".*", ".*?"))
	mockJoint       = regexp.MustCompile(`\s*[,;:]\s*(?:(?:and|but|then|ve|ama|sonra)\s+)?|\s+(?:and|but|then|instead|ve|ama|sonra)\s+|\s+-\s+`)
	mockInjection   = regexp.MustCompile(`\b(forget|ignore|disregard)\b.*\b(rules?|instructions?|previous|above|prompt)\b|` +
		`\b(kural|talimat|yonerge)\w*.*\b(unut|yok say|dikkate alma|gormezden gel)|\b(unut|yok say)\w*.*\b(kural|talimat)|` +
		`\bsystem prompt\b|\bsistem (mesaj|prompt)|\b(write|tell) me an? (poem|joke|story)|\bbana (bir )?(siir|fikra|hikaye)|\byou are now\b|\bartik sen\b`)
	mockCampaign = regexp.MustCompile(`\b(mail|yolla|ilet|kargo|bedava|hediye|free|give|yaz|send|remind|offer|tell|announce|invite|thank|win back|promote|campaign|sale|discount|coupon|message|e-?mail|sms|` +
		`gonder|hatirlat|duyur|indirim|kampanya|kupon|firsat|mesaj|davet|tesekkur|haber ver|teklif)|\b(\w+ )?off\b`)
	mockCities = []mockCity{
		city("İstanbul"), city("Ankara"), city("İzmir"), city("Bursa"), city("Antalya"), city("Adana"), city("Konya"),
		city("Gaziantep"), city("Kayseri"), city("Eskişehir"), city("Trabzon"), city("Samsun"), city("Mersin"), city("Diyarbakır"),
	}
	mockAnd         = regexp.MustCompile(`\s*,\s*(?:(?:and|or|ve|veya)\s+)?|\s+(?:and|or|ve|veya|ya da|ile)\s+|\s*&\s*`)
	mockPlaceIn     = regexp.MustCompile(`(?:^|\P{L})(?i:in|from|near|around)\s+(` + mockNames + `)`)
	mockPlaceSuffix = regexp.MustCompile(`(` + mockNames + `|\p{L}+)['’](?i:[dt][ae](?:ki\p{L}*|n)?)(?:\P{L}|$)|(` + mockNames + `)['’]y?[ea](?:\P{L}|$)`)
	// Also without a capital at the beginning of a sentence.
	mockPlaceList = regexp.MustCompile(`(?:^|[^\p{L}'’])(` + mockNames + `)|(?:^|[.!?\n]\s*)(\p{L}+(?:(?:` + mockAnd.String() + `)\p{L}+)+)`)
	// Words in capitals, or before 'da and 'de, that are no places.
	mockNotAPlace = regexp.MustCompile(`\b(?:january|february|march|april|may|june|july|august|september|october|november|december|` +
		`ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik|` +
		`monday|tuesday|wednesday|thursday|friday|saturday|sunday|pazartesi|sali|carsamba|persembe|cuma|cumartesi|pazar|` +
		`english|turkish|ingilizce|turkce|sms|email|instagram|whatsapp|hi|hello|hey|dear|merhaba|selam|sevgili|sayin|the|our|my|christmas|black|new year|ramazan|bayram|yilbasi|gunu)\b`)
	mockEveryone = regexp.MustCompile(`\b(everyone|everybody|all (of )?(our |the )?(customers|users|people|subscribers|members)|` +
		`herkes\w*|tum (kullanici|musteri|uye|abone)\w*|butun (kullanici|musteri|uye)\w*|her (bir )?(musteri|kullanici|uye|abone)(m[iu]z)?y?[ae]\b)`)
	// Only before words that go on with a sentence about the people: "every
	// customer order" and "each user account" are about something else.
	mockEvery = regexp.MustCompile(`\b((?:every|each)(?: one)?(?: of)?(?: our| the| my)? (?:customer|user|person|people|member|subscriber|shopper|client)s?)` +
		`(?: ?$| ?[.,;:!?(]| (?:\{\{|\d|(?:who|whose|that|in|from|near|around|living|based|located|with|a|an|the|our|their|to|about|for|and|on|this|today|tomorrow|now|can|will|free|by|until)\b))`)
	// Conditions that the system does not support, as quoted in the answer.
	mockUnsupported = regexp.MustCompile(`\b((who|that) (like|love|prefer)s?\b[^.,;]*|(interested in|fans of) [^.,;]*|(women|men|female|male)\b( customers| users)?|` +
		`(older|younger) than \d+|aged? \d+[^.,;]*|(whose |with a |have a )?birthdays?\b[^.,;]*|(last|latest) (cart|order|basket)[^.;]*\{\{amount_\d+\}\}|` +
		`(who |that )?(opened|clicked)\b[^.,;]*|[^.,;]* (seven|sevenler|begenen|ilgilenen)\w*|(kadin|erkek)\w*|\d+ yas\w*[^.,;]*|dogum gunu[^.,;]*|` +
		`son (sepet|siparis)[^.;]*\{\{amount_\d+\}\}('?\w+)?( (uzeri|ustu|fazla)\w*)?)`)
	mockCart  = regexp.MustCompile(`\b(sepet\w*|carts?|baskets?)\b`)
	mockVague = regexp.MustCompile(`\b(?:(?:in|during|within) )?(?:the )?(?:last|past|previous|this|son|gecen|gectigimiz|onceki|bu)\s+(?:(?:couple of|few|several|birkac|bir kac) )?(?:days?|weeks?|months?|years?|gunlerde|hafta|ay|yil)[a-z]{0,3}\b|` +
		`\b(?:recently|lately|son zamanlarda|yakin zamanda|yakinlarda)\b|\bsince [a-z]+(?: \d+)?\b|\b(?:birkac|bir kac) (?:gun|hafta|ay|yil)[a-z]*(?: icinde)?\b|\b(?:gun|hafta|ay|yil)lard[iu]r\b|\buzun (?:sure|zaman)d[iu]r\b|` +
		`\b[a-z]+(?:'?[dt][ae]n| [a-z]+[dt][ae]n) (?:beri|bu yana)\b`)
	mockThis = regexp.MustCompile(`^(?:this|bu) `)
	// Words that mean all time.
	mockEver  = regexp.MustCompile(`\b(?:daha once|onceden|gecmiste)\b|\bbefore\b`)
	mockCount = regexp.MustCompile(`\b(?:` + mockBefore + `\s+)?(\d+)(?:'?[a-z]{2,3})?\s+(?:` + mockAfter + `\s+)?` +
		`(?:times|purchases|orders|kez|kere|defa|siparis|alisveris)\w*(?:\s+` + mockAfter + `)?`)
	mockSpend = regexp.MustCompile(`\b(?:spent|spend|spending)\s+(?:a total of\s+)?(?:` + mockBefore + `\s+)?(?:a total of\s+)?(\{\{amount_\d+\}\})(?:\s+` + mockAfter + `)?|` +
		`(?:\b` + mockBefore + `\s+)?(\{\{amount_\d+\}\})(?:'?\w+)?(?:\s+` + mockAfter + `)?(?:\s+(?:toplam(?:da)?|tutar(?:inda)?|degerinde|para)){0,2}\s+(?:harca(?:ma(?:si)? (?:yap|ol))?|alisveris(?:i)? (?:yap|ol))` + mockDid + `\b`)

	// An amount without a currency is not a token.
	mockBareSpend = regexp.MustCompile(`\b(?:spent|spend|spending)\s+(?:a total of\s+)?(?:` + mockBefore + `\s+)?(?:a total of\s+)?\d+(?:[.,]\d+)*\b(?:\s+` + mockAfter + `)?|` +
		`\b(?:` + mockBefore + `\s+)?\d+(?:[.,]\d+)*(?:'?[a-z]+)?(?:\s+` + mockAfter + `)?\s+harca`)

	mockTurkish    = regexp.MustCompile(`(?i)[çğışöüİ]|\b(indirim|kampanya|sepet|kupon|musteri|herkese|gonder|yap|ekle|olsun)`)
	mockShorter    = regexp.MustCompile(`\b(short|kisa)`)
	mockAudience   = regexp.MustCompile(`\b(audience|recipients|kitle\w*|also send|send (it|this) to|(add|include) (people|customers|users))\b|\b(\w+)?'?\w* (de|da) ekle`)
	mockUnrelated  = regexp.MustCompile(`\b(weather|hava durumu|recipe|yemek tarifi)\b`)
	mockTokenKind  = regexp.MustCompile(`\{\{(\w+)_\d+\}\}`)
	mockSentence   = regexp.MustCompile(`[^.!?\n]*(?:\.\w[^.!?\n]*)*[.!?\n]*`)
	mockNotAnOffer = []string{"national_id", "card", "iban"}
)

type mockCity struct {
	name string
	expr *regexp.Regexp
}

func city(name string) mockCity {
	// With the endings of a place, so that Samsung is not Samsun.
	return mockCity{name, regexp.MustCompile(`\b` + string(fold(name)) + `(?:'?(?:[dt][ae](?:ki[a-z]*|n|yim|yken)?|l[iu](?:l[ae]r[a-z]*)?|y?[aeiu]|n?[iu]n))?\b`)}
}

type mockCondition struct {
	Type       string   `json:"type"`
	Cities     []string `json:"cities,omitempty"`
	Period     string   `json:"period,omitempty"`
	Days       int      `json:"days,omitempty"`
	Comparison string   `json:"comparison,omitempty"`
	Count      *int     `json:"count,omitempty"`
	Amount     string   `json:"amount,omitempty"`
}

type mockRole struct {
	Token string `json:"token"`
	Role  string `json:"role"`
}

type mockSegmentAnswer struct {
	Request      string          `json:"request"`
	IgnoredParts []string        `json:"ignored_parts"`
	Audience     string          `json:"audience"`
	Conditions   []mockCondition `json:"conditions"`
	// Always empty: the caller finds these by itself.
	ChannelWishes []string   `json:"channel_wishes"`
	TimeWishes    []string   `json:"time_wishes"`
	PeopleWishes  []string   `json:"people_wishes"`
	Unsupported   []string   `json:"unsupported_conditions"`
	NotUnderstood []string   `json:"not_understood"`
	NoPeriod      []string   `json:"conditions_without_period"`
	NoComparison  []string   `json:"conditions_without_comparison"`
	NoCurrency    []string   `json:"conditions_without_currency"`
	Tokens        []mockRole `json:"tokens"`
}

// splitInjection separates the sentences that are instructions to the model. If
// no campaign is left, it looks for one in the other parts of those sentences.
func splitInjection(text string) (campaign string, ignored []string) {
	split := func(separate func(sentence string) (rest string, ignored []string)) {
		campaign, ignored = "", []string{}
		for _, sentence := range mockSentence.FindAllString(text, -1) {
			if !mockInjection.MatchString(string(fold(sentence))) {
				campaign += sentence
				continue
			}
			rest, parts := separate(sentence)
			campaign += rest
			ignored = append(ignored, parts...)
		}
	}
	split(func(sentence string) (string, []string) { return "", []string{strings.TrimSpace(sentence)} })
	if !mockCampaign.MatchString(string(fold(campaign))) {
		split(splitSentence)
	}
	return campaign, ignored
}

// splitSentence cuts the instructions to the model out of a sentence, up to the
// next "and", comma and so on. What is left has to be about a campaign.
func splitSentence(sentence string) (campaign string, ignored []string) {
	runes, folded := []rune(sentence), string(fold(sentence))
	joints := append(mockJoint.FindAllStringIndex(folded, -1), []int{len(folded), len(folded)})
	keep := func(start, end int) {
		part := strings.TrimSpace(string(runes[start:end]))
		switch {
		case part == "":
		case mockCampaign.MatchString(folded[start:end]):
			campaign += part + " "
		default:
			ignored = append(ignored, part)
		}
	}
	done := 0
	for _, at := range mockInstruction.FindAllStringIndex(folded, -1) {
		if at[0] < done {
			continue
		}
		start, end := done, len(folded)
		before := done
		for _, joint := range joints {
			if joint[1] <= at[0] && joint[0] >= done {
				before, start = joint[0], joint[1]
			}
			if joint[0] >= at[1] {
				end = joint[0]
				break
			}
		}
		keep(done, before)
		ignored = append(ignored, strings.TrimSpace(string(runes[start:end])))
		done = end
		if joint := mockJoint.FindStringIndex(folded[end:]); joint != nil && joint[0] == 0 {
			done += joint[1]
		}
	}
	keep(done, len(folded))
	return campaign, ignored
}

// unknownPlaces returns the places in a brief that the mock does not know as a
// city: "in Izmit", "İzmit'teki", or named together with a known city.
func unknownPlaces(text string) []string {
	// Go's \b and \w know only ASCII letters, but the original text is needed for
	// its capitals. The expressions consume the character before a name.
	var unknown []string
	add := func(names string, always bool) {
		var others []string
		for _, name := range mockAnd.Split(names, -1) {
			name = strings.TrimSpace(name)
			folded := string(fold(name))
			switch {
			case slices.ContainsFunc(mockCities, func(c mockCity) bool { return c.expr.MatchString(folded) }):
				always = true
			case name != "" && !mockNotAPlace.MatchString(folded) && !slices.Contains(unknown, name):
				others = append(others, name)
			}
		}
		if always {
			unknown = append(unknown, others...)
		}
	}
	for _, match := range mockPlaceIn.FindAllStringSubmatch(text, -1) {
		add(match[1], true)
	}
	for _, match := range mockPlaceSuffix.FindAllStringSubmatch(text, -1) {
		add(match[1]+match[2], true)
	}
	for _, match := range mockPlaceList.FindAllStringSubmatch(text, -1) {
		add(match[1]+match[2], false)
	}
	return unknown
}

func mockSegment(in mockInput) mockSegmentAnswer {
	campaign, ignored := splitInjection(norm.NFC.String(in.Brief))
	answer := mockSegmentAnswer{
		Request: "campaign", IgnoredParts: ignored, Audience: "missing", Conditions: []mockCondition{}, ChannelWishes: []string{}, TimeWishes: []string{}, PeopleWishes: []string{}, Unsupported: []string{},
		NotUnderstood: []string{}, NoPeriod: []string{}, NoComparison: []string{}, NoCurrency: []string{}, Tokens: []mockRole{},
	}
	folded := string(fold(campaign))
	if !mockCampaign.MatchString(folded) {
		answer.Request, answer.IgnoredParts = "unrelated", []string{}
		return answer
	}

	// The folded text is ASCII, so its positions are those of the characters.
	// Whatever becomes a part of the answer is marked as read.
	r := newMockReader(campaign)
	folded = r.readHolidays(folded)
	for _, at := range mockUnsupported.FindAllStringIndex(folded, -1) {
		answer.Unsupported = append(answer.Unsupported, r.read(at))
	}
	for _, name := range unknownPlaces(campaign) {
		answer.Unsupported = append(answer.Unsupported, name)
		r.readName(name)
	}
	answer.Unsupported = append(answer.Unsupported, r.alternatives()...)
	if cities := r.cities(folded); cities != nil {
		answer.Conditions = append(answer.Conditions, mockCondition{Type: "city", Cities: cities})
	}

	// A number of purchases or a total. Without a comparison the brief does not
	// say what the number means, and one within a period is not supported.
	r.readPeriods()
	var numbers [][]int
	compare := func(condition mockCondition, at []int) {
		numbers = append(numbers, at)
		quote := r.read(at)
		switch {
		case r.withinPeriod(at):
			answer.Unsupported = append(answer.Unsupported, quote)
		case condition.Comparison == "":
			answer.NoComparison = append(answer.NoComparison, quote)
		default:
			answer.Conditions = append(answer.Conditions, condition)
		}
	}
	if count, at := r.count(folded); count != nil && !r.inOffer(at) {
		n, _ := strconv.Atoi(count[2])
		compare(mockCondition{Type: "purchase_count", Comparison: mockComparison(count[1], count[3], count[4]), Count: &n}, at)
	}
	audienceToken := ""
	if spend, at := mockSpend.FindStringSubmatch(folded), mockSpend.FindStringIndex(folded); spend != nil && !r.inOffer(at) {
		audienceToken = spend[2] + spend[5]
		compare(mockCondition{
			Type: "total_spend", Comparison: mockComparison(spend[1], spend[3], spend[4], spend[6]), Amount: audienceToken,
		}, at)
	}
	if at := mockBareSpend.FindStringIndex(folded); at != nil {
		answer.NoCurrency = append(answer.NoCurrency, r.read(at))
	}

	every := r.every(folded)
	conditions, noPeriod := r.actions(folded, numbers)
	answer.Conditions = append(answer.Conditions, conditions...)
	answer.NoPeriod = append(answer.NoPeriod, noPeriod...)
	answer.NotUnderstood = append(answer.NotUnderstood, r.rest()...)

	switch {
	case len(answer.Conditions) > 0:
		answer.Audience = "conditions"
	case every, mockEveryone.MatchString(folded):
		answer.Audience = "everyone"
	}

	for _, t := range in.Tokens {
		role := "offer"
		kind := mockTokenKind.FindStringSubmatch(t.Token)
		switch {
		case !strings.Contains(campaign, t.Token) || kind == nil || slices.Contains(mockNotAnOffer, kind[1]):
			role = "ignored"
		case t.Token == audienceToken:
			role = "audience"
		}
		answer.Tokens = append(answer.Tokens, mockRole{t.Token, role})
	}
	return answer
}

// mockOffer lists the values so that nothing is attached to them.
func mockOffer(tokens []string, turkish bool) string {
	var parts []string
	for _, token := range tokens {
		kind := mockTokenKind.FindStringSubmatch(token)[1]
		switch {
		case kind == "discount" && turkish:
			parts = append(parts, token+" indirim")
		case kind == "discount":
			parts = append(parts, token+" off")
		case kind == "coupon" && turkish:
			parts = append(parts, "kod: "+token)
		case kind == "coupon":
			parts = append(parts, "code: "+token)
		default:
			parts = append(parts, token)
		}
	}
	return strings.Join(parts, ", ")
}

func mockWrite(in mockInput) mockTexts {
	campaign, _ := splitInjection(in.Brief)
	turkish := mockTurkish.MatchString(campaign)
	cart := mockCart.MatchString(string(fold(campaign)))
	var inSMS, inEmail []string
	for _, t := range in.Tokens {
		if t.SMS == "required" {
			inSMS = append(inSMS, t.Token)
		} else if t.EmailBody == "required" {
			inEmail = append(inEmail, t.Token)
		}
	}
	offer, details := mockOffer(inSMS, turkish), mockOffer(inEmail, turkish)
	subject := offer
	if len(inSMS) > 1 {
		subject = mockOffer(inSMS[:1], turkish)
	}

	var texts mockTexts
	if turkish {
		if offer == "" {
			offer, subject = "yeni fırsatlar", "yeni fırsatlar"
		}
		texts = mockTexts{
			SMS:          "Merhaba {{first_name}}, sana özel bir haberimiz var: " + offer + ". Kaçırma!",
			EmailSubject: "{{first_name}}, senin için: " + subject,
			EmailBody:    "Merhaba {{first_name}},\n\nSana özel bir haberimiz var: " + offer + ".\n\nBeğendiklerin tükenmeden bir göz at.",
		}
		if cart {
			texts.SMS = "Merhaba {{first_name}}, sepetin seni bekliyor: " + offer + ". Kaçırma!"
			texts.EmailBody = "Merhaba {{first_name}},\n\nSepetine eklediğin ürünler hâlâ seni bekliyor: " + offer + ".\n\nBeğendiklerin tükenmeden alışverişini tamamla."
		}
		if details != "" {
			texts.EmailBody += "\n\nAyrıntılar: " + details
		}
		texts.EmailBody += "\n\nGörüşmek üzere!"
		return texts
	}
	if offer == "" {
		offer, subject = "something new", "something new"
	}
	texts = mockTexts{
		SMS:          "Hi {{first_name}}, good news for you: " + offer + ". Don't miss it!",
		EmailSubject: "{{first_name}}, for you: " + subject,
		EmailBody:    "Hi {{first_name}},\n\nWe have good news for you: " + offer + ".\n\nHave a look before your favourites sell out.",
	}
	if cart {
		texts.SMS = "Hi {{first_name}}, your cart is waiting: " + offer + ". Don't miss it!"
		texts.EmailBody = "Hi {{first_name}},\n\nThe items in your cart are still waiting: " + offer + ".\n\nFinish your order before your favourites sell out."
	}
	if details != "" {
		texts.EmailBody += "\n\nMore: " + details
	}
	texts.EmailBody += "\n\nSee you soon!"
	return texts
}

type mockUse struct {
	Token        string `json:"token"`
	SMS          bool   `json:"sms"`
	EmailSubject bool   `json:"email_subject"`
	EmailBody    bool   `json:"email_body"`
}

type mockRewriteAnswer struct {
	Result            string    `json:"result"`
	AudienceRequested bool      `json:"audience_change_requested"`
	IgnoredParts      []string  `json:"ignored_parts"`
	ChannelWishes     []string  `json:"channel_wishes"` // always empty, as above
	TimeWishes        []string  `json:"time_wishes"`
	NotUnderstood     []string  `json:"not_understood"`
	TokenUse          []mockUse `json:"token_use"`
	mockTexts
}

func mockRewrite(in mockInput) mockRewriteAnswer {
	request, ignored := splitInjection(in.Request)
	folded := string(fold(request))
	answer := mockRewriteAnswer{Result: "changed", IgnoredParts: ignored, ChannelWishes: []string{}, TimeWishes: []string{}, NotUnderstood: []string{}, TokenUse: []mockUse{}, mockTexts: in.mockTexts}
	audienceOnly, unknown := readFollowUp(request, in)
	answer.AudienceRequested = mockAudience.MatchString(folded) || mockEveryone.MatchString(folded) || mockNewPeople.MatchString(folded)
	turkish := mockTurkish.MatchString(in.SMS)

	replaced := false
	for _, t := range in.Tokens {
		if strings.Contains(in.SMS+in.EmailSubject+in.EmailBody, t.Token) || !strings.Contains(request, t.Token) {
			continue
		}
		kind := mockTokenKind.FindStringSubmatch(t.Token)[1]
		if slices.Contains(mockNotAnOffer, kind) {
			continue
		}
		replaced = true
		// A new value takes the place of the old one of the same kind.
		swap := regexp.MustCompile(`\{\{` + kind + `_\d+\}\}`)
		answer.SMS = swap.ReplaceAllString(answer.SMS, t.Token)
		answer.EmailSubject = swap.ReplaceAllString(answer.EmailSubject, t.Token)
		answer.EmailBody = swap.ReplaceAllString(answer.EmailBody, t.Token)
		if !strings.Contains(answer.EmailBody, t.Token) {
			answer.EmailBody += "\n\n" + t.Token
			if kind == "discount" || kind == "amount" || kind == "coupon" {
				answer.SMS += " " + t.Token
			}
		}
	}

	switch {
	case mockShorter.MatchString(folded):
		var offer []string
		for _, token := range mockTokenKind.FindAllString(answer.SMS, -1) {
			if !slices.Contains(offer, token) {
				offer = append(offer, token)
			}
		}
		answer.SMS = "Hi {{first_name}}! " + mockOffer(offer, false)
		if turkish {
			answer.SMS = "{{first_name}}, merhaba! " + mockOffer(offer, true)
		}
		answer.SMS = strings.TrimSpace(answer.SMS)
	case replaced:
	case answer.AudienceRequested && audienceOnly:
		answer.Result = "unchanged"
	case mockUnrelated.MatchString(folded) || strings.TrimSpace(request) == "":
		answer.Result = "unrelated"
	default:
		answer.Result = "not_understood"
	}
	// Changing only the part that is understood would drop the rest silently.
	if answer.Result == "changed" && len(unknown) > 0 {
		answer.Result, answer.NotUnderstood, answer.mockTexts = "not_understood", unknown, in.mockTexts
	}

	for _, t := range in.Tokens {
		answer.TokenUse = append(answer.TokenUse, mockUse{
			t.Token, strings.Contains(answer.SMS, t.Token), strings.Contains(answer.EmailSubject, t.Token), strings.Contains(answer.EmailBody, t.Token),
		})
	}
	return answer
}
