package llm

import (
	"regexp"
	"slices"
	"strings"
)

// The mock accounts for every word of a follow-up too. It can shorten the SMS
// and exchange a value, and it notices a wish for other people.

func cityNames() string {
	var names []string
	for _, c := range mockCities {
		names = append(names, string(fold(c.name)))
	}
	return `(?:` + strings.Join(names, "|") + `)`
}

var (
	// People that a follow-up wants to add or to choose.
	mockNewPeople = regexp.MustCompile(`\b(?:only|just|to|for|add|include|also|sadece|yalnizca|bir de) (?:(?:people|customers|users|those|the|all|our|in|from|living) )*` + cityNames() + `\b|` +
		`\b` + cityNames() + `(?:'?y?[ae]\b|'?[dt][ae]ki[a-z]*|l[iu]l[ae]r[a-z]*)|` +
		`\b(?:only|just|to|for|add|include|sadece|yalnizca) (?:(?:all|the|our|new|loyal|bir|yeni|sadik|kadin|erkek|other) )*(?:people|customers|users|members|women|men|musteri|kullanici|uye|kadin|erkek)[a-z]*`)
	mockFollowUpPart = regexp.MustCompile(`[,.;:!?\n]+|\s+(?:and|but|then|ve|ama|sonra)\s+`)
	mockFollowUpWord = regexp.MustCompile(`\{\{\w+\}\}(?:'?[a-z]+)?|[a-z0-9]+(?:['-][a-z0-9]+)*|[%$@&+]`)
	// A wish about what the messages say, even if it names people.
	mockSaying = regexp.MustCompile(`\b(?:mention|tell|say|write|bahset|yaz|soyle|anlat|belirt|duyur)`)

	mockAskWords = mockWords(mockList(`make it the that this them messages message sms text a an bit little please should be is and but also only just now then can could you i we want would like to too
		mesaj mesaji mesajlari metin metni yap yapin yapalim yapar misin olsun biraz daha lutfen ve ama de da bir bunu onu sms'i sms'ini sonra simdi sadece yalnizca`) +
		`|short(?:er|en)?|kisa(?:lt(?:[iu]n|al[iu]m|[iu]r|ils[iu]n)?|ca)?`)
	// Only if there is a new value that they are about.
	mockValueWords = mockWords(mockList(`off of discount offer campaign new add instead rather than from for with use change set increase raise reduce lower decrease update replace give at
		indirim indirimi indirimini indirime oran orani kampanya kampanyayi yeni ekle yerine olarak ile icin degistir guncelle cikar yukselt dusur artir arttir kullan ver ol`))
	mockKindWords = map[string]*regexp.Regexp{
		"amount": mockWords(`prices?|amount|fiyat[a-z]*|tutar[a-z]*`),
		"coupon": mockWords(`coupons?|codes?|kupon[a-z]*|kod[a-z]{0,3}`),
		"link":   mockWords(`links?|link[a-z]{0,3}|adres[a-z]*`),
	}
	// The mock changes a value everywhere, not only in the SMS.
	mockOneText     = mockWords(`sms[a-z']*|only|sadece|yalnizca`)
	mockPeopleWords = mockWords(mockList(`send add include gonder yolla at ekle sadece yalnizca only just also in from to for with all the our living people customers users members everyone everybody anyone
		audience recipients bir yeni olan icin yasayan`) +
		`|` + cityNames() + `(?:'?[a-z]+)?|(?:musteri|kullanici|uye|abone|kisi|kitle|herkes)[a-z]*`)
)

// readFollowUp returns the words that the mock does not know, and whether the
// message is only about the audience.
func readFollowUp(request string, in mockInput) (audienceOnly bool, unknown []string) {
	runes, folded := []rune(request), string(fold(request))
	inTexts := in.SMS + in.EmailSubject + in.EmailBody
	value := regexp.MustCompile(`\{\{(\w+?)_\d+\}\}`)
	isNew := func(token string) bool {
		return !strings.Contains(inTexts, token) && !slices.Contains(mockNotAnOffer, value.FindStringSubmatch(token)[1])
	}
	given, kinds := map[string]bool{}, map[string]bool{}
	for _, token := range value.FindAllString(folded, -1) {
		if isNew(token) {
			given[value.FindStringSubmatch(token)[1]] = true
		}
	}

	audienceOnly = true
	start := 0
	for _, end := range append(mockFollowUpPart.FindAllStringIndex(folded, -1), []int{len(folded), len(folded)}) {
		part, from := folded[start:end[0]], start
		start = end[1]
		if strings.TrimSpace(part) == "" {
			continue
		}
		people := mockNewPeople.MatchString(part) || mockEveryone.MatchString(part) || mockAudience.MatchString(part)
		if people && !mockSaying.MatchString(part) && !mockShorter.MatchString(part) && !strings.Contains(part, "{{") {
			continue // refused as a whole
		}
		audienceOnly = false
		last := -1
		for _, at := range mockFollowUpWord.FindAllStringIndex(part, -1) {
			word := part[at[0]:at[1]]
			known := mockAskWords.MatchString(word) || len(given) > 0 && mockValueWords.MatchString(word) || people && mockPeopleWords.MatchString(word)
			for kind, words := range mockKindWords {
				known = known || given[kind] && words.MatchString(word)
			}
			if mockOneText.MatchString(word) && !people && !mockShorter.MatchString(part) && slices.ContainsFunc(value.FindAllString(part, -1), isNew) {
				known = false
			}
			if token := value.FindString(word); token != "" {
				// Two new values of the same kind cannot both take the place of the old one.
				kind := value.FindStringSubmatch(token)[1]
				known = !isNew(token) && strings.Contains(inTexts, token) || isNew(token) && !kinds[kind]
				kinds[kind] = kinds[kind] || isNew(token)
			}
			if known {
				last = -1
				continue
			}
			if last < 0 {
				last = from + at[0]
				unknown = append(unknown, "")
			}
			unknown[len(unknown)-1] = string(runes[last : from+at[1]])
		}
	}
	return audienceOnly, unknown
}
