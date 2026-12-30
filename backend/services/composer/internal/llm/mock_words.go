package llm

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
)

// The words that the mock knows. They decide only what it asks about: a word
// that is not here and not a part of a condition stops the brief, so a missing
// word costs a question, and never people who get a message by mistake.

const (
	// Endings of a Turkish noun, without those that change its meaning, as in
	// "indirimsiz" and "indirimli".
	mockNounEnd = `(?:'?(?:l[ae]r)?(?:[iu]?m[iu]z?|[iu]n[iu]z|s?[iu])?n?(?:[iu]n|y?[iuae]|[dt][ae](?:n|ki)?|y?l[ae]|c[ae])?)`
	// Forms of a Turkish verb that ask for something or say what is planned.
	mockVerbEnd = `(?:y?[iuae]l[iu]m|y?[iu]n(?:[iu]z)?|m[ae]k|m[ae]y[iae]|s[iu]n(?:l[ae]r)?|[ae]y[iu]m|y[ae]y[iu]m|m[ae]l[iu]y?[iu]?[zm]?|` +
		`[iu]?yoru[zm]|[iu]yor|y?[ae]c[ae]g[iu][zm]|[iae]r m[iu]s[iu]n(?:[iu]z)?|[iu]r m[iu]s[iu]n|[iae]b[iu]l[iu]r ?m[iu]y[iu][zm]?)?`
)

func mockWords(expr string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + expr + `)$`) }

func mockList(words string) string { return strings.Join(strings.Fields(words), "|") }

var (
	// Function words. They can stand inside a description of people.
	mockPlainWords = mockWords(mockList(`
		ve de da ki bi ama fakat ancak ile icin bir bu su o onlar onlara bunlar bunlara onlari kendilerine hem lakin
		olan olanlar olanlara olanlari olup olarak var kisi biri birine urun urunu urunun urunler urunleri sey seyler seyi
		tum tumu tumune butun her hepsi hepsine sadece yalnizca bizim bizden magazamizdan magazadan sitemizden siteden
		hala henuz bile halen artik toplam toplamda uzere diye gibi
		the a an and but to of in at for from with by who whose that which are is was were be been their them they our us we it its this these those
		all any some just only please have has had did do does something anything items item products product things still yet stuff ppl target
		shop store site also so as into then one my me i id like would want`) +
		`|(?:musteri|kullanici|uye|abone|kisi)` + mockNounEnd + `|(?:yasa|otur)(?:yan|an)(?:lar[a-z]*|a)?|ikamet|eden(?:ler[a-z]*|e)?|bulunan(?:lar[a-z]*|a)?|` +
		`people|persons?|customers?|users?|members?|subscribers?|shoppers?|clients?|anyone|folks|live|lives|living|based|located|residing|reside|herkes[a-z]*|everyone|everybody|kitle(?:miz|ye)?|hedef|audience`)

	// What a campaign is made of, and what the marketer wants to do with it.
	mockOfferWords = mockWords(`\{\{\w+\}\}(?:l[iu]k)?` + mockNounEnd + `|(?:indirim|hakki|kampanya|kupon|kod|kupon kodu|firsat|teklif|hediye|fiyat|mesaj|sms|mail|e-?mail|e-?posta|metin|icerik|konu|baslik|hatirlatma|duyuru|` +
		`bildirim|davet|haber|bilgi|kargo|teslimat|sezon|koleksiyon|stok|acilis|etkinlik|surpriz|avantaj|link|adres|numara|telefon numarasi|magaza|site|uygulama|marka|gun|hafta|ay|hafta sonu|son|bugun|yarin|aksam|sabah|` +
		`tarih|saat|dil|ton|uslup|emoji|cumle|satir|kelime|karakter|isim|ad|sepet hatirlatmasi|liste|segment|iade|garanti|degisim|hak|oran|firma|yaz|kis|bahar|sonbahar|ilkbahar|bayram|yilbasi|ramazan|cuma|efsane|cumartesi|pazar|pazartesi|sali|carsamba|persembe|` +
		`ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik)` + mockNounEnd + `|` +
		`(?:gonder|yolla|ilet|at|yaz|duyur|hatirlat|bildir|sun|ver|yap|tanimla|olustur|hazirla|anlat|bahset|vurgula|ekle|kullan|et|ed|davet et|kutla|soyle|belirt|uygula|kazandir|baslat|planla|tasarla|yayinla|paylas|` +
		`cagir|kur|ol|iste|istiyor|dusun|don|geri kazan|kazan|tesvik et|bekle|kacir|incele|kesfet|basla|gel|git|bit|sur|ac|cik|goster|dene)` + mockVerbEnd + `|` +
		mockList(`tesekkur tesekkurler tebrik lutfen merhaba selam sevgili degerli kiymetli hemen simdi acele geri tekrar yeniden ucretsiz bedava gecerli gecerlidir kadar varan ekstra ek net anneler babalar sevgililer
		ogretmenler gunu gunune gunumuz ozlem ozledik istiyorum istiyoruz isterim lazim gerek gerekiyor lutfen basladi baslayacak bitiyor geldi acildi cikti oldugunu acildigini basladigini geldigini bittigini
		kacirma kacirmasinlar tukenmeden bitmeden once sonra onlem onumuzdeki yapilacak verilecek surecek gonderilecek olacak olsun olmali degerinde hakkinda dair ait diyelim deyin bana bize
		send sends sending offer offering offers give giving get remind reminder reminding tell telling announce invite inviting thank thanks reward rewarding win back promote write draft create prepare make run launch
		let know say want need help
		campaign campaigns sale sales discount discounts coupon coupons code codes gift gifts card cards voucher deal deals off percent worth free shipping delivery price prices message messages email emails e-mail mail sms text texts
		subject note thank-you reminder reminders notification bonus promo promotion details link more info use using valid until till starts start starting ends end ending begins on by waiting waits
		today tomorrow tonight now soon week weekend weekly month season summer winter spring autumn fall holiday holidays year christmas easter black friday monday tuesday wednesday thursday saturday sunday
		january february march april may june july august september october november december
		about out our collection collections arrivals arrival opening event news good hi hello hey dear up here there when what how can could should will if your you see check visit come complete finish going into over`))

	// Harmless in an offer, but a condition next to people or a purchase:
	// "yeni sezon" and "yeni müşteriler", "bought shoes" and "20% off shoes".
	mockLooseWords = mockWords(`(?:ayakkabi|mont|elbise|kazak|pantolon|gomlek|canta|ceket|tisort|t-shirt|bot|cizme|sneaker|kaban|etek|sort|mayo|gozluk|aksesuar|saat|parfum|kozmetik|makyaj|telefon|laptop|bilgisayar|tablet|kulaklik|mobilya|` +
		`giyim|kiyafet|kategori|model|kitap|oyuncak|cihaz|hali|perde|kahve)` + mockNounEnd + `|` +
		mockList(`yeni ozel ilk iyi guzel buyuk kucuk kisa uzun samimi resmi sicak eglenceli nazik net cok daha en az biraz hizli sinirli sureli secili bol super harika muhtesem indirimli kampanyali popular populer
		kislik yazlik sezonluk ayni son butce sik sade acik eski devam
		new special first best great nice friendly short warm casual formal polite fun simple clear brief big small quick limited exclusive selected discounted popular extra early late last next latest very more most lovely exciting
		shoes shoe coats coat jackets jacket dresses dress shirts shirt bags bag jeans sneakers boots boot phones laptops sweaters accessories clothes clothing swimwear sunglasses perfume furniture books toys watches
		old other loyal top seasonal`))

	// They say how the messages should be. In a clause that names nobody, the
	// other words belong to that wish.
	mockStyleWords = mockWords(`(?:ton|dil|uslup|mesaj|metin|sms|emoji|cumle|konu|baslik|icerik|kelime|isim)` + mockNounEnd + `|(?:yaz|vurgula|bahset|kullan|belirt|soyle|anlat|deginin|degin)` + mockVerbEnd + `|` +
		`kullanma(?:y[iu]n)?|yazma(?:y[iu]n)?|olsun|olmali|olmasin|samimi|resmi|kisa|sicak|eglenceli|tone|friendly|short|keep|write|mention|use|emojis?|casual|formal|polite|warm|messages?|text|subject|wording|language|style|say|sound|avoid`)

	// Never a part of an offer: they change who gets the campaign.
	mockNeverOffer = mockWords(`haric|(?:gonder|yolla|ilet|at|ver|yap)m[ae](?:y[iu]n(?:iz)?|s[iu]n)?|eger|ise|if|[a-z]+(?:iysa|iyse|rsa|rse|ksa|issa|sartiyla)|disinda|disindaki[a-z]*|degil|except|excluding|exclude|excluded|besides|unless|veya|ya|yahut|or|either|` +
		`(?:sepet|alisveris|siparis|satin|satinal|odeme|harca)[a-z]*|carts?|baskets?|buy|buyers?|bought|buying|purchas(?:e|ed|es|ing)|ordered|orders?|shopped|spen[dt]|added|paid|` +
		`(?:ogrenci|ogretmen|kadin|erkek|emekli|memur|doktor|hemsire|anne|baba|genc|yasli|evli|bekar|sadik|aktif|pasif|vip|premium)(?:l[ae]r[a-z]*|[ae]|ye|ya)?|` +
		`students?|teachers?|nurses?|doctors?|women|men|woman|man|female|male|moms?|mothers?|dads?|fathers?|parents?|retirees|seniors?|vips?|premium|active|inactive|dormant|married|single|loyal|gamers?|fans?|` +
		`[a-z]{3,}(?:m[ae]y[ae]n|y[ae]n)(?:l[ae]r[a-z]*)?|[a-z]{2,}[ae]nl[ae]r[a-z]*|[a-z]+l[ae]r[ae]`)

	mockOfferStart = mockWords(`about|announce|announcing|promote|promoting|introducing|introduce|launch|launching|celebrate|celebrating|mention|say|saying`)
	mockOfferEnd   = mockWords(`to|for|who|whose|if|with|people|customers?|users?|members?|subscribers?|shoppers?|clients?|those|anyone|everyone|everybody|and`)
	mockThatOur    = mockWords(`our|we|the|it|there|new|a`)
	mockWhat       = mockWords(`[a-z]+(?:[dt][ae]|l[ae]r[iu]n)|ozel`)
	mockToThem     = mockWords(`(?:musteri|kullanici|uye|abone|kisi)(?:l[ae]r)?(?:[iu]?m[iu]z)?y?[ae]|(?:[a-z']*[dt][ae]ki|[a-z]+(?:[ae]n|m[iu]s))l[ae]r(?:[iu]?m[iu]z)?[ae]|herkese|onlara|istanbul'?a|[a-z]{3,}[ae]na`)
	mockPeople     = mockWords(`ppl|(?:musteri|kullanici|uye|abone|kisi)[a-z]*|people|persons?|customers?|users?|members?|subscribers?|shoppers?|clients?`)
	mockOnly       = mockWords(`only|just|sadece|yalnizca`)
	mockThoseWith  = mockWords(`(?:olan|olmayan|bulunan)(?:l[ae]r[a-z]*|a)?`)
	mockOfPlace    = mockWords(`gecerli|(?:magaza|sube)[a-z]*|stores?|shops?|branch(?:es)?`)
	mockWhen       = mockWords(`(?:hafta|sonu|gunu|bugun|yarin|aksam|sabah|cuma|cumartesi|pazar|pazartesi|sali|carsamba|persembe|bayram|yilbasi|ramazan|yaz|kis|once|her)[a-z]*|[a-z]+[dt][ae]`)
	mockMany       = mockWords(`[a-z]{4,}l[ae]r`)
	mockMonth      = mockWords(`(?:ocak|subat|mart|nisan|mayis|haziran|temmuz|agustos|eylul|ekim|kasim|aralik|january|february|march|april|may|june|july|august|september|october|november|december)[a-z']*`)
	mockOr         = mockWords(`or|veya|ya|yahut`)
	mockApart      = mockWords(`to|for|from|icin|and|but|ama`)
	mockGoods      = mockWords(`urun[a-z]*|items?|products?|things?`)
	mockEnglishBuy = mockWords(`bought|purchased|ordered|buy|buying|purchasing|ordering|added|shopped|purchase|order`)
	mockNever      = mockWords(`hic|hicbir|never|ever|at|all|nothing|bugune|kadar`)
)

// rest returns every part of the brief that the mock has not understood. Words
// of the offer and of wishes about the messages do not count.
func (r *mockReader) rest() []string {
	r.reportPeriods()
	r.reportConditionWords()
	for first := 0; first < len(r.Words); {
		last := first
		for last+1 < len(r.Words) && r.Words[last+1].Clause == r.Words[first].Clause {
			last++
		}
		r.reportClause(first, last)
		first = last + 1
	}

	var parts []string
	for i := 0; i < len(r.Words); i++ {
		if !r.reported[i] {
			continue
		}
		first, last := i, i
		for j := i + 1; j < len(r.Words) && r.Words[j].Clause == r.Words[i].Clause; j++ {
			if r.reported[j] {
				last = j
			} else if r.known[j] || !mockPlainWords.MatchString(r.Words[j].Text) {
				break
			}
		}
		parts = append(parts, r.quote(first, last))
		i = last
	}
	return parts
}

// reportConditionWords finds words that narrow down people, the cart or a
// purchase: "yeni müşteriler", "sepetine mont ekleyen", "bought shoes".
func (r *mockReader) reportConditionWords() {
	loose := func(i int) bool {
		word := r.Words[i].Text
		if strings.HasPrefix(word, "{{amount") {
			next := r.word(i + 1)
			return next != "off" && next != "gift" && next != "discount" && !strings.HasPrefix(next, "indirim") && !strings.HasPrefix(next, "hediye")
		}
		return mockLooseWords.MatchString(word)
	}
	inClause := func(i, from int) bool {
		return i >= 0 && i < len(r.Words) && r.Words[i].Clause == r.Words[from].Clause && !r.Words[i].Offer
	}
	// back goes on as long as the words belong to the same description.
	back := func(from int, ofPeople bool) {
		goods := false
		for i := from - 1; inClause(i, from) && !r.known[i]; i-- {
			switch word := r.Words[i].Text; {
			case mockGoods.MatchString(word) && !ofPeople:
				goods = true
			case mockGoods.MatchString(word), mockApart.MatchString(word):
				return
			case loose(i):
				r.reported[i] = true
			case !mockPlainWords.MatchString(word):
				// "Kampanya ürünü ekleyen", "hafta sonu alışveriş yapan"
				if !strings.HasPrefix(word, "{{") && !ofPeople && (goods || mockWhen.MatchString(word)) {
					r.reported[i] = true
				}
				return
			}
		}
	}
	// ahead is for "who bought winter coats", "who have a coupon".
	ahead := func(from int) {
		for i := from + 1; inClause(i, from) && !r.known[i]; i++ {
			switch word := r.Words[i].Text; {
			case strings.HasPrefix(word, "{{") && !loose(i), word == "about", word == "should":
				return
			case !mockPlainWords.MatchString(word) || word == "want" || word == "like":
				r.reported[i] = true
			}
		}
	}
	for _, a := range r.Actions {
		first, last := a.Words[0], a.Words[len(a.Words)-1]
		for i := first; i <= last; i++ {
			if !r.known[i] && !mockPlainWords.MatchString(r.Words[i].Text) && !mockNever.MatchString(r.Words[i].Text) {
				r.reported[i] = true
			}
		}
		back(first, false)
		next := r.word(last + 1)
		if mockEnglishBuy.MatchString(r.Words[last].Text) || mockCart.MatchString(r.Words[last].Text) && (next == "on" || next == "in" || next == "during") {
			ahead(last)
		}
	}
	for i, w := range r.Words {
		switch next := r.word(i + 1); {
		case mockPeople.MatchString(w.Text):
			back(i, true)
			// "yeni İstanbul müşterileri"
			if i > 1 && r.known[i-1] && inClause(i-2, i) && !r.known[i-2] && mockLooseWords.MatchString(r.Words[i-2].Text) {
				r.reported[i-2] = true
			}
			// "customers with a gift card", but not "with 20% off"
			if next == "with" && !strings.Contains(r.word(i+2)+r.word(i+3)+r.word(i+4), "{{") {
				ahead(i + 1)
			}
		case w.Text == "who" || w.Text == "whose":
			ahead(i)
		case mockThoseWith.MatchString(w.Text) && !r.known[i] && inClause(i-1, i) && !r.known[i-1] && !mockPlainWords.MatchString(r.Words[i-1].Text) && r.Words[i-1].Text != "gecerli":
			r.reported[i-1] = true // "kuponu olanlar"
		case r.isCity(i) && inClause(i+1, i) && mockOfPlace.MatchString(next):
			r.reported[i+1] = true // about a shop, not about where people live
		}
	}
}

// word returns "" outside of the brief.
func (r *mockReader) word(i int) string {
	if i < 0 || i >= len(r.Words) {
		return ""
	}
	return r.Words[i].Text
}

func (r *mockReader) reportClause(first, last int) {
	const (
		none = iota
		english
		turkish
		discounted // after "20% off"
	)
	unknown := func(i int) bool {
		word := r.Words[i].Text
		return !r.known[i] && !r.Words[i].Offer && (mockNeverOffer.MatchString(word) && !mockPlainWords.MatchString(word) ||
			!mockPlainWords.MatchString(word) && !mockOfferWords.MatchString(word) && !mockLooseWords.MatchString(word) && !mockStyleWords.MatchString(word))
	}

	// A clause without people that says how the messages should be.
	style, people := false, false
	for i := first; i <= last; i++ {
		word := r.Words[i].Text
		style = style || mockStyleWords.MatchString(word)
		people = people || r.known[i] || mockPeople.MatchString(word) ||
			unknown(i) && (mockNeverOffer.MatchString(word) && !mockOr.MatchString(word) && !mockCart.MatchString(word) || i > first && (r.word(i-1) == "for" || r.word(i-1) == "to" || mockOnly.MatchString(r.word(i-1))) ||
				i < last && (r.word(i+1) == "icin" || mockOnly.MatchString(r.word(i+1))) || mockMany.MatchString(word))
	}
	if style && !people {
		return
	}

	about := none
	for i := first; i <= last; i++ {
		word := r.Words[i].Text
		switch {
		case word == "off":
			about = discounted
		case mockOfferStart.MatchString(word), word == "that" && mockThatOur.MatchString(r.word(i+1)):
			about = english
		case (about == english || about == discounted) && (r.known[i] || mockOfferEnd.MatchString(word)):
			about = none
		case about == turkish && r.inPeriod(i):
			about = none // "almayanlara son 30 gün için" goes on with the people
		case mockToThem.MatchString(word):
			about = turkish
		}
		if !unknown(i) || r.never(i) {
			continue
		}
		switch {
		case mockOr.MatchString(word) && i > first && i < last && r.inOfferWords(i-1) && (r.inOfferWords(i+1) || r.word(i+1) == "da" && r.inOfferWords(i+2)):
		case strings.Trim(word, "0123456789") == "" && mockMonth.MatchString(r.word(i+1)):
			// "8 Mart"
		case mockCart.MatchString(word) && (about != none || !people) && r.Has("added_to_cart"):
			// The people are chosen, and this is what they are reminded of.
		case mockNeverOffer.MatchString(word):
			r.reported[i] = true
		case about == none && !r.beforeDiscount(i, last), about == discounted && !r.isGoods(i, last):
			r.reported[i] = true
		}
	}
}

// never is for words of "never bought" that the condition has taken up.
func (r *mockReader) never(i int) bool {
	return mockNever.MatchString(r.Words[i].Text) && r.Has("not_purchased")
}

// inPeriod is true for a word of a period of the audience.
func (r *mockReader) inPeriod(i int) bool {
	return slices.ContainsFunc(r.spans, func(p audience.Period) bool { return p.Start <= r.Words[i].Start && r.Words[i].End <= p.End })
}

// isGoods tells "20% off hats to people" from "20% off engineers in Ankara".
func (r *mockReader) isGoods(i, last int) bool {
	for j := i + 1; j <= last; j++ {
		if word := r.Words[j].Text; r.known[j] || mockOfferEnd.MatchString(word) || word == "in" {
			return word == "to" || word == "for"
		}
	}
	return false
}

func (r *mockReader) inOfferWords(i int) bool {
	return !r.known[i] && !r.reported[i] && (mockOfferWords.MatchString(r.word(i)) || mockLooseWords.MatchString(r.word(i)))
}

// beforeDiscount is true for the goods in "kışlık botlarda %20 indirim".
func (r *mockReader) beforeDiscount(i, last int) bool {
	for j := i + 1; j <= min(i+3, last); j++ {
		if strings.HasPrefix(r.Words[j].Text, "{{") {
			return mockWhat.MatchString(r.Words[j-1].Text) && !r.known[j-1]
		}
		if r.known[j] || mockNeverOffer.MatchString(r.Words[j].Text) || mockPeople.MatchString(r.Words[j].Text) {
			return false
		}
	}
	return false
}
