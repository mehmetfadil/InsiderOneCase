package drafting

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// Wishes that the system cannot fulfil: a choice of channels, a sending time and
// a number of people.
// The model has to report them too, but the clear ones are found here, so that
// they stop a brief or a follow-up whatever the model says.

const (
	channelsMessage = "Every campaign uses both channels: people get the SMS and the email if they agreed to them. " +
		"It cannot be limited to one channel or use another one. Remove this part, or ask for both SMS and email."
	timeMessage = `Messages cannot be scheduled. They are sent as soon as the campaign is approved. ` +
		`Remove the sending time. A date of the offer, such as "valid until Friday", can stay.`
	peopleMessage = "The number of people cannot be limited. Everyone who matches the audience and agreed to a channel gets the campaign. " +
		"Remove this part, or describe a smaller audience, for example with a city or a period."
)

// The expressions see the text without capitals and accents.
const (
	sms     = `(?:sms|text messages?|kisa mesaj)`
	email   = `(?:e-?mails?|e-?posta|mail)`
	channel = `(?:` + sms + `|` + email + `)`
	other   = `(?:whatsapp|telegram|viber|messenger|instagram|facebook|twitter|tiktok|push|in-app)`

	// Words that can stand between "send a" and the channel.
	adjectives = `(?:(?:short|friendly|quick|warm|nice|brief|single|reminder|marketing|promotional|thank-you|new|small|formal|casual|fun|polite|personal|personali[sz]ed|simple) )*`
	turkishBy  = `(?:'?y?l[ae]| ile| uzerinden| yoluyla| araciligiyla| kanaliyla)`
	toSend     = `(?:gonder|yolla|ilet)`
	throwIt    = `at(?:al[iu]m|[iu]n|[iu]n[iu]z|mak|s[iu]n|ar|[iu]yoru[zm]|[iu]ls[iu]n|[iu]lacak)?\b`
	sendNot    = `(?:gonderme|yollama|iletme|atma|gonderilme|yazma|kullanma|isteme|gitme)(?:y[iu]n(?:[iu]z)?|s[iu]n|yel[iu]m|yal[iu]m|yecek|yacak|den|dan|z)?\b`
	people     = `(?:customers|people|everyone|everybody|users|members|shoppers|buyers|clients|them|those|anyone)`
)

// phrase is an expression that counts only between certain other words.
type phrase struct {
	expr           *regexp.Regexp
	unless, before *regexp.Regexp // what must not follow and must not come before
}

func (p phrase) find(text string) [][]int {
	var found [][]int
	for _, at := range p.expr.FindAllStringIndex(text, -1) {
		if (p.unless == nil || !p.unless.MatchString(text[at[1]:])) && (p.before == nil || !p.before.MatchString(text[:at[0]])) {
			found = append(found, at)
		}
	}
	return found
}

var (
	// "SMS and email" is no choice, and neither is "not only SMS".
	bothChannels = regexp.MustCompile(`\b` + channel + `(?: ?[&+/] ?| (?:and|ve|ile|as well as)(?: (?:also|an?|the|by|via|one))* )` + channel)
	notOnly      = regexp.MustCompile(`\bnot (?:only|just) |\b(?:sadece|yalnizca) ` + channel + turkishBy + `? degil`)

	// "Text" also means the words of a message.
	anSMS    = regexp.MustCompile(`\b(?:` + sms + `|text (?:(?:all|the|our|every) )*` + people + `|(?:an?|by|via) ` + adjectives + `text)\b`)
	anEmail  = regexp.MustCompile(`\b` + email + `(?:[^r]|$)`)
	partOfIt = `(?:subject|body|text|address|version|greeting|link|signature|title|konu|basli|metn|icerig|govde|adres)`

	// These limit the channels, also if both are named.
	limits = []phrase{
		{expr: regexp.MustCompile(`\b(?:only|just|solely|exclusively|nothing but) (?:(?:via|by|through|with|use|using|send|sending|as|an?|over|per|want|need) )*` + channel + `\b`),
			unless: regexp.MustCompile(`^(?:'| (?:should|must|needs?|is|has|shorter|longer|short|friendl|` + partOfIt + `))`),
			before: regexp.MustCompile(`\b(?:change|edit|shorten|rewrite|update|make) $`)},
		{expr: regexp.MustCompile(`\b` + channel + ` only\b`), before: regexp.MustCompile(`\b(?:in|change|edit|shorten|rewrite|update)(?: the)? $`)},
		{expr: regexp.MustCompile(`\b(?:sadece|yalnizca|yalniz) (?:bir |tek )?` + channel + turkishBy + `?\b`),
			unless: regexp.MustCompile(`^(?:'| ?(?:kisa|uzun|samimi|resmi|daha|emoji|icinde|kism|degis|duzenle|duzelt|guncelle|bolum|taraf|` + partOfIt + `))`)},
		{expr: regexp.MustCompile(`\b(?:sadece|yalnizca|yalniz) ` + channel + `'?y?[iu] (?:` + toSend + `|kullan|` + throwIt + `)[a-z]*`)},
		{expr: regexp.MustCompile(`\bsend(?:ing)? only the ` + channel + `\b`), unless: regexp.MustCompile(`^ ` + partOfIt)},
		{expr: regexp.MustCompile(`\b` + channel + ` yeter(?:li)?\b`)},
		{expr: regexp.MustCompile(`\b(?:no|not|without|except|excluding|skip|instead of|rather than)(?: (?:an?|any|the|by|via|through|as))* ` + channel + `\b`),
			unless: regexp.MustCompile(`^ (?:longer|shorter|over|above|should|without|` + partOfIt + `)`)},
		{expr: regexp.MustCompile(`\b(?:do not|don'?t|never|not)(?: (?:want|need|to|send|sending|use|them|customers|people|an?|any|the|out))+ ` + channel + `\b`),
			unless: regexp.MustCompile(`^ (?:longer|over|above|without|` + partOfIt + `)`)},
		{expr: regexp.MustCompile(`\b(?:remove|delete|cancel|drop|disable|turn off) (?:the )?` + channel + `\b`), unless: regexp.MustCompile(`^ ` + partOfIt)},
		{expr: regexp.MustCompile(`\b` + channel + `(?:'?(?:y?[iu]|l[ae]r[iu]?))? (?:hic )?(?:` + sendNot + `|ist[ei]m[iu]yor[a-z]*|olmasin|olmadan|yok\b|haric|degil|disinda|yerine|gerek yok|gerekmez|lazim degil|iptal|sil\b|silin|kaldir[a-z]*)`)},
		{expr: regexp.MustCompile(`\bsms'?siz\b`)},
		{expr: regexp.MustCompile(`\b(?:via|by|through|an?|either|send)(?: the)? ` + channel + ` or (?:an? |by |via |the )?` + channel + `\b`)},
		{expr: regexp.MustCompile(`\b` + channel + turkishBy + `? (?:veya|ya da) ` + channel + `(?:` + turkishBy + `\b| (?:` + toSend + `|` + throwIt + `)[a-z]*)`)},
		// Another channel.
		{expr: regexp.MustCompile(`\b(?:via|by|through|over|using) (?:an? )?` + other + `\b(?: notifications?| messages?)?`), before: contactUs},
		{expr: regexp.MustCompile(`\bsend [^.,;!?\n]*?(?:\b(?:an?|on|out|as) )` + adjectives + other + `\b(?: notifications?| messages?)?`)},
		{expr: regexp.MustCompile(`\b` + other + `(?:'?[dt][ae]n|` + turkishBy + `| mesaj[iu]?| bildirim[iu]?)?(?: [^\s.,;!?]+){0,5} (?:` + toSend + `|` + throwIt + `)[a-z]*`)},
		{expr: regexp.MustCompile(`\bcall (?:(?:all|the|our) )*` + people + `|\btelefonla ara(?:y[iu]n|yal[iu]m)?\b`)},
	}

	// These name one channel for sending. They count if the other one is not named.
	sending = []phrase{
		{expr: regexp.MustCompile(`\bsend(?:ing)? (?:out )?(?:the |our |this )?` + channel + `\b`), unless: regexp.MustCompile(`^ ` + partOfIt)},
		{expr: regexp.MustCompile(`\bsend(?:ing)?\b[^.,;!?\n]*?\b(?:an?|one|as) ` + adjectives + `(?:` + channel + `|text)\b`), unless: regexp.MustCompile(`^ ` + partOfIt)},
		{expr: regexp.MustCompile(`\b(?:via|by|through|using|over|per) (?:an? )?` + adjectives + channel + `\b`), before: contactUs},
		{expr: regexp.MustCompile(`(?:^|[.,;:!?\n] ?|\b(?:please|and|to|then) )(?:e-?mail|text|sms|mail) (?:(?:all|the|our|every|to) )*` + people + `\b`)},
		{expr: regexp.MustCompile(`\b` + channel + turkishBy + `(?:[ .,;!?\n]|$)`), unless: regexp.MustCompile(`^(?:ulas|iletisim|cevap|yanit|basvur)`)},
		{expr: regexp.MustCompile(`\b` + channel + `(?:'?(?:y?[iu]|l[ae]r[iu]?))?(?: olarak| mesaj[iu]?| hatirlatmasi| duyurusu| bildirimi)?(?: [^\s.,;!?]+){0,4} ` + toSend + `[a-z]*`)},
		{expr: regexp.MustCompile(`\b` + channel + `(?:'?(?:y?[iu]|l[ae]r[iu]?))?(?: mesaj[iu]?)? (?:` + throwIt + `|cek(?:el[iu]m|[iu]n)?\b|gitsin)`)},
	}
	// In a follow-up, these are about the text.
	producing = []phrase{
		{expr: regexp.MustCompile(`\b(?:write|draft|create|prepare|make|compose|generate|run|launch|need|want|do) (?:me )?(?:an?|one) ` + adjectives + channel + `\b`), unless: regexp.MustCompile(`^ ` + partOfIt)},
		{expr: regexp.MustCompile(`\b` + channel + ` (?:campaign|blast|reminder|newsletter|kampanya|hatirlatma|duyuru)[a-z]*`)},
		{expr: regexp.MustCompile(`\b` + channel + `(?: mesaj[iu]?| metni)? (?:hazirla|olustur|tasarla|yaz(?:[iu]n|al[iu]m|[iu]n[iu]z)?\b)[a-z]*`)},
		{expr: regexp.MustCompile(`\b[a-z]+l[ae]r(?:[iu]?m[iu]z)?[ae] (?:bir |tek )?` + channel + `(?:[.,;!?\n]|$)`)},
	}
	contactUs = regexp.MustCompile(`\b(?:contact|reply|reach|unsubscribe|us|respond|answer|order|follow us)(?: us)? $`)
)

const (
	weekday = `(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday)`
	months  = `(?:january|february|march|april|may|june|july|august|september|october|november|december)`
	clockEN = `at (?:\d{1,2}(?:[:.]\d{2})?(?: ?[ap]\.?m\b)?|noon|midnight)`
	dayPart = `(?: (?:morning|noon|afternoon|evening|night))?`
	whenEN  = `(?:(?:first thing )?tomorrow` + dayPart + `|tonight|(?:this|in the) (?:morning|afternoon|evening)|(?:(?:on|next|this|coming) )+` + weekday + dayPart +
		`|next (?:week|month)|every (?:day|week|month|` + weekday + `)|daily|weekly|later|in \d+ (?:minutes?|hours?|days?|weeks?)|\d+ (?:minutes?|hours?|days?|weeks?) (?:later|from now)` +
		`|on (?:the )?\d{1,2}(?:st|nd|rd|th)?(?: of)?(?: ` + months + `)?|on ` + months + ` \d{1,2}(?:st|nd|rd|th)?|after (?:the )?(?:weekend|holiday|midnight|noon)|` + clockEN + `)`

	weekdayTR = `(?:pazartesi|sali|carsamba|persembe|cuma|cumartesi|pazar)`
	monthTR   = `(?:ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)`
	hour      = `(?:\d{1,2}(?:[:.]\d{2})?|bir|iki|uc|dort|bes|alti|yedi|sekiz|dokuz|on|on bir|on iki)`
	clockTR   = `(?:saat ` + hour + `(?:'?[dt][ae]|'?[dt][ae]n sonra| gibi| civari(?:nda)?)|\d{1,2}[:.]\d{2}'?[dt][ae]|\d{1,2}'[dt][ae])\b`
	partTR    = `(?:sabah|ogle|ogleden sonra|ogleden once|aksam|gece|aksamustu)(?:leyin|a|e)?\b`
	// These name a day but are not enough by themselves far from the verb.
	vagueTR = `(?:(?:bu |gelecek |onumuzdeki )?hafta sonu|gelecek (?:hafta|ay)|(?:onumuzdeki|haftaya)(?: (?:hafta|ay))?|her (?:gun|hafta|ay|sabah|aksam|` + weekdayTR + `)|(?:bu )?` + partTR + `|sonra|daha sonra|ileride)`
	dayTR   = `(?:yarin|her ` + weekdayTR + `|ogleden sonra|bu aksam|haftaya|(?:bu |gelecek |onumuzdeki |haftaya )?` + weekdayTR + `(?: gunu)?|\d{1,2} ` + monthTR + `(?:'?[dt][ae]| gunu)?|\d+ (?:dakika|saat|gun|hafta) sonra|ayin \d{1,2}'?[a-z]{0,3}[dt][ae])`
	// Up to "gonder" and so on. "Gonderen" is about somebody else.
	sendVerb = `(?:` + toSend + `(?:[iu]n(?:[iu]z)?|el[iu]m|al[iu]m|s[iu]n|[iu]ls[iu]n|[iu]lecek|[iu]lmel[iu]|ecegiz|mek [a-z]+|er m[iu]s[iu]n(?:[iu]z)?|yel[iu]m|y[iu]n)?|` + throwIt + `)`
)

var (
	// In a clause that says "until", "starts" and so on, the time is about the offer.
	offerTime = regexp.MustCompile(`\b(?:until|till|valid|starts?|starting|begins?|ends?|ending|opens?|opening|event|expires?|between|from)\b`)
	// What stands directly after a time that belongs to the offer.
	offerAfter = regexp.MustCompile(`^(?: [^\s.,;!?]+){0,4} (?:icin|kadar|dek|ozel|basla|bit(?:en|iyor|ecek|er)|gecerli|sona|acil|yapilacak|duzenlen|gerceklesecek|olacak|var)`)

	times = []phrase{
		{expr: regexp.MustCompile(`\b(?:send|deliver|launch|publish|post|text|e-?mail)\b[^.,;!?\n]*? ` + whenEN + `\b`)},
		{expr: regexp.MustCompile(`(?:^|[.;!?\n] ?|, )` + whenEN + `,? (?:please )?(?:send|text|e-?mail|deliver|launch)\b`)},
		{expr: regexp.MustCompile(`\b(?:sent|delivered|go(?:es)? out|going out|wait(?: with (?:it|this|sending))?) (?:until )?` + whenEN + `\b`)},
		{expr: regexp.MustCompile(`\bschedule (?:it|this|them|the (?:campaign|messages?|send)|a |an |for |sending)[^.,;!?\n]*|\bscheduled for\b`)},
		{expr: regexp.MustCompile(`\b(?:` + dayTR + `(?: ` + partTR + `)?(?:,? ` + clockTR + `)?|` + vagueTR + `(?: ` + clockTR + `)?|` + clockTR + `)(?: (?:olarak|onu|bunu|bu|mesaji|mesajlari|mesaj|kampanyayi|` + channel + `))* ` + sendVerb + `(?:[^a-z]|$)`)},
		{expr: regexp.MustCompile(`\b(?:` + dayTR + `(?: ` + partTR + `)?(?:,? ` + clockTR + `)?|(?:` + vagueTR + ` )?` + clockTR + `),?(?: [^\s.,;!?]+)* ` + sendVerb + `(?:[^a-z]|$)`)},
		{expr: regexp.MustCompile(`\b` + toSend + `[a-z]*(?: [^\s.,;!?]+)? (?:` + dayTR + `(?: ` + partTR + `)?|` + clockTR + `)(?:[.,;!?\n]|$)`)},
		{expr: regexp.MustCompile(`\b(?:ileri tarih[a-z]*|zamanla(?:y[iu]n|yal[iu]m)?\b)`)},
		// One channel after the other.
		{expr: regexp.MustCompile(`\b` + channel + `[^.!?\n]*\b(?:sonra|ardindan|then|afterwards|followed by)\b[^.!?\n]* ` + channel + `\b`)},
	}
	// In "send ... on Friday", what makes the day a sending time stands before it.
	sendAnchor = regexp.MustCompile(`(?:\b(?:send|deliver|launch|publish|post|sent|it|this|them|campaigns?|messages?|sms|e-?mails?|offer|off|discount|coupon|code|reminder|out|in [a-z]+(?: and [a-z]+)?|` + people + `)|#) $`)
	atTheEnd   = regexp.MustCompile(whenEN + `$`)
	atTheStart = regexp.MustCompile(`^(?:` + dayTR + `(?: ` + partTR + `)?|(?:` + vagueTR + ` )?` + clockTR + `)`)
)

// A number of people to send to. Only words that cannot stand between a number
// and something else, as in "at most 2 orders", may stand before the people.
const (
	numberEN = `(?:\d+(?:[.,]\d+)*(?: ?k|(?: hundred| thousand))?|(?:an? |one |two |three |five |ten )?(?:hundred|thousand)|two|three|four|five|six|seven|eight|nine|ten|twenty|thirty|forty|fifty)`
	someEN   = `(?: (?:random|randomly|chosen|selected|lucky|different|of|the|our|my|your|new|old|loyal|active|best|top|other|more))*`
	countEN  = numberEN + someEN + ` (?:people|persons?|customers?|users?|members?|shoppers?|buyers?|clients?|recipients?|subscribers?)\b`
	numberTR = `(?:\d+(?:[.,]\d+)*(?: ?bin)?|(?:(?:iki|uc|dort|bes|alti|yedi|sekiz|dokuz|on|yirmi|otuz|kirk|elli|altmis|yetmis|seksen|doksan|yuz|bin) ?)+)`
	someTR   = `(?: ?(?:tane|adet|rastgele|sansli|farkli|yeni|eski|sadik|aktif|en iyi|istanbullu|(?:istanbul|ankara|izmir|bursa|antalya|adana|konya)(?:l[iu]|'?[dt][ae]ki)))*`
	countTR  = numberTR + someTR + ` ?(?:kisi|musteri|kullanici|uye|abone|insan|alici)(?:m[iu]z)?`
)

var peopleLimits = []phrase{
	{expr: regexp.MustCompile(`\b(?:(?:at|the) most|(?:no|not) more than|up to|max(?:imum)?(?: of)?|only|just|first|exactly|fewer than|less than|under|top|random) ` + countEN)},
	{expr: regexp.MustCompile(`\b(?:not|never|n't) [^.,;!?\n]*?\bmore than ` + countEN)},
	{expr: regexp.MustCompile(`\b(?:to|for) (?:(?:the|at least|about|around|more than|over|any|some) )*` + countEN),
		// "We sold to 100 people" and "close to 100 people" tell a fact.
		before: regexp.MustCompile(`\b(?:(?:sold|sent|delivered|shipped|given|gave) (?:[^\s.,;!?]+ ){0,3}|close |next )$`)},
	{expr: regexp.MustCompile(`\b(?:text|e-?mail|message|target|remind|invite|notify|pick|choose|select|tell|reach|contact) (?:(?:the|any|some|about|around) )*` + countEN)},
	{expr: regexp.MustCompile(`\b` + countEN + ` (?:max(?:imum)?|at most|only|or (?:less|fewer)|is enough|are enough)\b`)},
	{expr: regexp.MustCompile(`\b(?:limit|cap|restrict)(?:ed|ing)? (?:[a-z]+ ){0,3}(?:audience|recipients|people|customers|users|members)(?: [a-z]+)? (?:to|at) ` + numberEN + `\b`)},
	{expr: regexp.MustCompile(`\b(?:limit|cap|restrict)(?:ed|ing)? [^.,;!?\n]*?(?:to|at) ` + countEN)},

	{expr: regexp.MustCompile(`\b(?:en fazla|en cok|maksimum|maks|max|azami|ilk|sadece|yalnizca|yalniz|rastgele|tam|toplam(?:da)?) (?:bir (?:kisi|musteri|kullanici|uye)|` + countTR + `)[a-z]*`),
		unless: regexp.MustCompile(`^'`)},
	// "100 kişiye gönder", "100 kişiyi geçmesin", but not "100 kişiye ulaştık".
	{expr: regexp.MustCompile(`\b` + countTR + `(?:y?[ea])\b(?: (?:kadar|gonder|yolla|ilet)[a-z]*)?`),
		unless: regexp.MustCompile(`^(?: [^\s.,;!?]+){0,3} [a-z]+[dt][iu]k\b`),
		// "500 TL altı müşteriye" has no number of people.
		before: regexp.MustCompile(`#(?:'?[a-z]+)? $`)},
	{expr: regexp.MustCompile(`\b` + countTR + `(?:y?[iu] (?:gec|as)m[a-z]+|y?l[ae] (?:sinir|kisit)[a-z]*|d[ae]n (?:fazla|cok)(?:s[iu]n[ae])? [a-z]*(?:m[ae]|m[ae]y[iu]n|m[ae]s[iu]n)\b|l[iu]k (?:bir )?(?:grup|grub|liste|kitle|segment|sinir|limit|kota)[a-z]*| (?:sinir|limit|kota)[a-z]*| (?:sec|yeter|olsun|hedefle)[a-z]*)`)},
	{expr: regexp.MustCompile(`\b(?:(?:kisi|musteri|kullanici|alici|uye) (?:say[iu]s[iu]|limit|sinir)|kitle|alicilar)[a-z]* (?:[a-z]+ ){0,2}` + numberTR + `[^.,;!?\n]*?\b(?:sinir|kisit|olsun|gecm|asm)[a-z]*`)},
}

// requests holds quotes of the wishes that the system cannot fulfil.
type requests struct{ channels, times, people []string }

// findRequests looks for the clear ones in a masked brief or follow-up. The
// quotes still have tokens.
func findRequests(text string, brief bool) requests {
	// Values such as {{email_1}} name no channel.
	hidden := masking.Placeholder.ReplaceAllStringFunc(text, func(token string) string { return strings.Repeat("#", len(token)) })
	runes, folded := []rune(text), audience.Fold(hidden)
	quote := func(places [][]int) []string {
		slices.SortFunc(places, func(a, b []int) int { return a[0] - b[0] })
		var quotes []string
		end := 0
		for _, at := range places {
			if at[0] < end {
				continue
			}
			end = at[1]
			quotes = append(quotes, strings.Trim(string(runes[at[0]:at[1]]), " \n.,;:!?"))
		}
		return quotes
	}
	blank := func(s string) string { return strings.Repeat("_", len(s)) }

	var channels [][]int
	left := bothChannels.ReplaceAllStringFunc(notOnly.ReplaceAllStringFunc(folded, blank), blank)
	for _, p := range limits {
		channels = append(channels, p.find(left)...)
	}
	if anSMS.MatchString(folded) != anEmail.MatchString(folded) {
		phrases := sending
		if brief {
			phrases = slices.Concat(sending, producing)
		}
		for _, p := range phrases {
			channels = append(channels, p.find(left)...)
		}
	}

	var sendingTimes [][]int
	for i, p := range times {
		for _, at := range p.find(folded) {
			found := folded[at[0]:at[1]]
			switch i {
			case 0:
				when := atTheEnd.FindStringIndex(found)
				before := found[:when[0]]
				if offerTime.MatchString(before) || !sendAnchor.MatchString(before) && !strings.HasPrefix(found[when[0]:], "at ") {
					continue
				}
			case 5:
				// "Yarına kadar" does not get here, because of its ending.
				if when := atTheStart.FindStringIndex(found); when != nil && offerAfter.MatchString(found[when[1]:]) {
					continue
				}
			}
			sendingTimes = append(sendingTimes, at)
		}
	}
	var numbers [][]int
	for _, p := range peopleLimits {
		numbers = append(numbers, p.find(folded)...)
	}
	return requests{quote(channels), quote(sendingTimes), quote(numbers)}
}

// readRequests puts together what is found here and what the model reports.
func readRequests(text masking.Masked, brief bool, channels, times, people []string) (requests, error) {
	found := findRequests(text.Text, brief)
	channels, err := quotes(channels, text.Tokens)
	if err != nil {
		return requests{}, err
	}
	if times, err = quotes(times, text.Tokens); err != nil {
		return requests{}, err
	}
	if people, err = quotes(people, text.Tokens); err != nil {
		return requests{}, err
	}
	for _, list := range [][]string{found.channels, found.times, found.people} {
		for i := range list {
			list[i] = masking.Fill(list[i], text.Tokens)
		}
	}
	found.add(channels, times, people)
	return found, nil
}

// add takes over what the model reports, unless it is known already.
func (r *requests) add(channels, times, people []string) {
	merge := func(known *[]string, more []string) {
		for _, quote := range more {
			if !covered(quote, *known) && !slices.ContainsFunc(*known, func(k string) bool { return covered(k, []string{quote}) }) {
				*known = append(*known, quote)
			}
		}
	}
	merge(&r.channels, channels)
	merge(&r.times, times)
	merge(&r.people, people)
}

// covered reports whether a quote is a part of one of the others.
func covered(quote string, others []string) bool {
	return slices.ContainsFunc(others, func(o string) bool { return strings.Contains(normal(o), normal(quote)) })
}

// problem returns nil if there is nothing that the system cannot do.
func (r requests) problem() *Problem {
	var messages []string
	for _, wish := range []struct {
		quotes  []string
		message string
	}{{r.channels, channelsMessage}, {r.times, timeMessage}, {r.people, peopleMessage}} {
		if len(wish.quotes) > 0 {
			messages = append(messages, wish.message)
		}
	}
	if messages == nil {
		return nil
	}
	return &Problem{Kind: UnsupportedRequest, Message: strings.Join(messages, " "), Conditions: r.all()}
}

func (r requests) all() []string { return slices.Concat(r.channels, r.times, r.people) }
