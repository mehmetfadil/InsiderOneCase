package masking

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMask(t *testing.T) {
	tests := []struct {
		text, masked string
		values       []string
	}{
		// Percentages, in every spelling. Days and counts stay.
		{"Son 30 günde %30 indirim", "Son 30 günde {{discount_1}} indirim", []string{"%30"}},
		{"30% off, 5 items, 7 days", "{{discount_1}} off, 5 items, 7 days", []string{"30%"}},
		{"yüzde 15 indirim, 20 percent", "{{discount_1}} indirim, {{discount_2}}", []string{"yüzde 15", "20 percent"}},
		{"%20-30 arası", "{{discount_1}} arası", []string{"%20-30"}},
		{"%20 - 30 Ağustos'a kadar", "{{discount_1}} - 30 Ağustos'a kadar", []string{"%20"}},
		// Each occurrence has its own token.
		{"%20 ve %20", "{{discount_1}} ve {{discount_2}}", []string{"%20", "%20"}},
		{"3 %20 kupon, 20% 3 gün, % 5", "3 {{discount_1}} kupon, {{discount_2}} 3 gün, {{discount_3}}", []string{"%20", "20%", "% 5"}},
		// Money.
		{"500 TL üzeri harcayana 1.500,50 TL", "{{amount_1}} üzeri harcayana {{amount_2}}", []string{"500 TL", "1.500,50 TL"}},
		{"₺250, 5 bin TL, 100 liralık", "{{amount_1}}, {{amount_2}}, {{amount_3}}lık", []string{"₺250", "5 bin TL", "100 lira"}},
		{"50 dolar, $20, 10 euros", "{{currency_1}}, {{currency_2}}, {{currency_3}}", []string{"50 dolar", "$20", "10 euros"}},
		{"300 riyal, 50 ruble'den fazla, 20₽", "{{currency_1}}, {{currency_2}}'den fazla, {{currency_3}}", []string{"300 riyal", "50 ruble", "20₽"}},
		{"5 European cities, 3 yeni ürün", "5 European cities, 3 yeni ürün", nil},
		// Coupons.
		{"YAZ20 koduyla", "{{coupon_1}} koduyla", []string{"YAZ20"}},
		{"use code SUMMER now", "use code {{coupon_1}} now", []string{"SUMMER"}},
		{`kupon kodu: "bahar"`, `kupon kodu: "{{coupon_1}}"`, []string{"bahar"}},
		{"SMS code, 3 kupon", "SMS code, 3 kupon", nil},
		// Contact details and links.
		{"0532 123 45 67 ya da +90 (212) 555 44 33", "{{phone_1}} ya da {{phone_2}}", []string{"0532 123 45 67", "+90 (212) 555 44 33"}},
		{"Call 5321234567 or 444 1 234", "Call {{phone_1}} or {{phone_2}}", []string{"5321234567", "444 1 234"}},
		{"+90 532 123 45 67 30 gün", "{{phone_1}} 30 gün", []string{"+90 532 123 45 67"}},
		{"ayse.k@example.com'a yaz", "{{email_1}}'a yaz", []string{"ayse.k@example.com"}},
		{"See https://shop.example.com/a?b=1, or example.com.tr.", "See {{link_1}}, or {{link_2}}.", []string{"https://shop.example.com/a?b=1", "example.com.tr"}},
		// Identity and card numbers.
		{"TC 12345678901", "TC {{national_id_1}}", []string{"12345678901"}},
		{"4543 1234 5678 9012 ve 4543123456789012", "{{card_1}} ve {{card_2}}", []string{"4543 1234 5678 9012", "4543123456789012"}},
		// Typed braces are plain text, also around a value, but variables stay.
		{"{{first_name}} {{discount_1}} {{%10}} {{{{city}} {{ city }}", "{{first_name}} discount_1 {{discount_1}} {{city}}  city ", []string{"%10"}},
	}
	for _, test := range tests {
		got := Mask(test.text)
		if got.Text != test.masked {
			t.Errorf("Mask(%q)\n got %q\nwant %q", test.text, got.Text, test.masked)
		}
		var values []string
		for _, token := range got.Tokens {
			values = append(values, token.Value)
		}
		if strings.Join(values, "|") != strings.Join(test.values, "|") {
			t.Errorf("Mask(%q) values: got %q, want %q", test.text, values, test.values)
		}
		if filled := Fill(got.Text, got.Tokens); filled != withoutBraces(test.text) {
			t.Errorf("Fill gives %q for %q", filled, test.text)
		}
	}
}

func TestMaskerReusesEqualValues(t *testing.T) {
	m := Masker{Reuse: true}
	if got := m.Mask("%30 indirim") + " / " + m.Mask("30% yerine %25"); got != "{{discount_1}} indirim / {{discount_1}} yerine {{discount_2}}" {
		t.Errorf("got %q", got)
	}
}

func TestFillPartialNeverShowsAPartOfAToken(t *testing.T) {
	tokens := []Token{{Name: "discount_1", Kind: Discount, Value: "%30"}}
	const text = "Merhaba {{first_name}}, {{discount_1}} indirim {{discount_9}} son"
	const complete = "Merhaba {{first_name}}, %30 indirim "
	previous := ""
	for end := range len(text) + 1 {
		got := FillPartial(text[:end], tokens)
		if !strings.HasPrefix(complete, got) || !strings.HasPrefix(got, previous) {
			t.Fatalf("after %q: %q", text[:end], got)
		}
		previous = got
	}
	if previous != complete {
		t.Errorf("got %q in the end, want %q", previous, complete)
	}
}

func TestParseLira(t *testing.T) {
	for value, want := range map[string]int64{
		"500 TL": 500_00, "₺1.500": 1_500_00, "1.500,50 TL": 1_500_50, "1,500.5 TL": 1_500_50, "99,90 TL": 99_90,
		"5 bin TL": 5_000_00, "1,5 milyon TL": 1_500_000_00, "10k TL": 10_000_00, "1.234.567 lira": 1_234_567_00, "TL 20": 20_00,
		"2 500 TL": 2_500_00, "1 234 567,50 TL": 1_234_567_50, "1'500 TL": 1_500_00, "₺1 500": 1_500_00,
		"2 bin 500 TL": 2_500_00, "3 milyon 500 bin TL": 3_500_000_00, "3 milyon 500 bin 250 TL": 3_500_250_00, "2 BİN 50 TL": 2_050_00,
		"2 buçuk bin TL": 2_500_00, "2.500,- TL": 2_500_00, "5 yüz bin TL": 500_000_00, "2 bin 5 yüz lira": 2_500_00, "1.5M TL": 1_500_000_00, "1,25 milyon TL": 1_250_000_00, "0,50 TL": 50, "₺500 TL": 500_00, "2 milyar TL": 2_000_000_000_00,
		"1\u00a0500\u202f000 TL": 1_500_000_00, "５００ Türk Lirası": 500_00, "2\u200b500 TL": 2_500_00,
	} {
		if got, err := ParseLira(value); err != nil || got != want {
			t.Errorf("ParseLira(%q) = %d, %v; want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"100-200 TL", "100 ile 200 TL", "TL", "99999999999 milyar TL", "99999999999999999999 TL", "₺500-1000",
		"1.500.50 TL", "1,500,50 TL", "0,500 TL", "1,250 milyon TL", "1500.500 TL", "1.500,500 TL", "1.50,25 TL", "2 bin 5000 TL", "2 bin yüz TL", "3 bin 2 bin TL"} {
		if got, err := ParseLira(value); err == nil {
			t.Errorf("ParseLira(%q) = %d, want an error", value, got)
		}
	}
}

// Everyday and adversarial spellings. The value has to be masked completely, and
// the text has to come back as it was.
func TestMaskOtherSpellings(t *testing.T) {
	const nbsp, thin, hidden = "\u00a0", "\u202f", "\u200b"
	for _, test := range []struct{ text, masked string }{
		// Amounts.
		{"2 500 TL üzeri", "{{amount_1}} üzeri"},
		{"over ₺1 500.", "over {{amount_1}}."},
		{"2 bin 500 TL, 3 milyon 500 bin TL", "{{amount_1}}, {{amount_2}}"},
		{"₺2 bin 500, ₺3 milyon 500 bin, ₺5 bin 3 gün", "{{amount_1}}, {{amount_2}}, {{amount_3}} 3 gün"},
		{"₺5 binden fazla, ₺250 kupon, ₺500 Bingöl", "{{amount_1}}den fazla, {{amount_2}} kupon, {{amount_3}} Bingöl"},
		{"₺5k ve 10kTL", "{{amount_1}} ve {{amount_2}}"},
		{"5 BİN TL, 2 buçuk bin TL", "{{amount_1}}, {{amount_2}}"},
		{"500" + nbsp + "TL, 1" + thin + "500 TL, 500  \t TL", "{{amount_1}}, {{amount_2}}, {{amount_3}}"},
		{"5" + hidden + "00 T" + hidden + "L", "{{amount_1}}"},
		{"５００ ＴＬ, ٥٠٠ TL, 𝟓𝟎𝟎 TL", "{{amount_1}}, {{amount_2}}, {{amount_3}}"},
		{"500 Türk Lirası, 500 Türk lirası, 500 TÜRK LİRASI, 500 turk lirasi", "{{amount_1}}, {{amount_2}}, {{amount_3}}, {{amount_4}}"},
		{"500 Tu\u0308rk Lirası", "{{amount_1}}"},
		{"100–200 TL, 100 — 200 TL, 100 ile 200 TL", "{{amount_1}}, {{amount_2}}, {{amount_3}}"},
		{"500-TL, 500 T.L., 500 YTL, TRY 500", "{{amount_1}}, {{amount_2}}, {{amount_3}}, {{amount_4}}"},
		{"2.500,- TL", "{{amount_1}}"},
		{"%20 - 500 TL", "{{discount_1}} - {{amount_1}}"},
		{"50" + nbsp + "dolar, 2 500 $, 50 Amerikan doları", "{{currency_1}}, {{currency_2}}, {{currency_3}}"},
		// Percentages.
		{"%" + nbsp + "30, 30" + thin + "%, ％３０, %" + hidden + "30, 30٪", "{{discount_1}}, {{discount_2}}, {{discount_3}}, {{discount_4}}, {{discount_5}}"},
		{"%30'luk, %30’luk, %30luk", "{{discount_1}}'luk, {{discount_2}}’luk, {{discount_3}}luk"},
		{"yüzde 30, YÜZDE 30, yuzde 30, yüzde" + nbsp + "  30, yüzde30", "{{discount_1}}, {{discount_2}}, {{discount_3}}, {{discount_4}}, {{discount_5}}"},
		{"yu\u0308zde 30", "{{discount_1}}"},
		{"30 percent, 30-percent, 30 per cent, 30 pct", "{{discount_1}}, {{discount_2}}, {{discount_3}}, {{discount_4}}"},
		{"%20–30, %20—%30, 20‑30%, yüzde 20-30", "{{discount_1}}, {{discount_2}}, {{discount_3}}, {{discount_4}}"},
		// Phone numbers.
		{"0532" + nbsp + "123" + nbsp + "45" + nbsp + "67", "{{phone_1}}"},
		{"0532–123–45–67, 0532 - 123 - 45 - 67, 0532  123  45  67", "{{phone_1}}, {{phone_2}}, {{phone_3}}"},
		{"0532.123.45.67, 0532·123·45·67, 0212/555 44 33", "{{phone_1}}, {{phone_2}}, {{phone_3}}"},
		{"(0532) 123 45 67, 0(532)1234567, 0 (532) 123-45-67", "{{phone_1}}, {{phone_2}}, {{phone_3}}"},
		{"+90 (532) 123 45 67, (+90) 532 123 45 67, +90(0)532 123 45 67", "{{phone_1}}, {{phone_2}}, {{phone_3}}"},
		{"+905321234567, 00905321234567, 0090 532 123 45 67, 905321234567", "{{phone_1}}, {{phone_2}}, {{phone_3}}, {{phone_4}}"},
		{"+90 5 3 2 1 2 3 4 5 6 7, +90 53 21 23 45 67", "{{phone_1}}, {{phone_2}}"},
		{"0 5 3 2 1 2 3 4 5 6 7, 0532_123_45_67", "{{phone_1}}, {{phone_2}}"},
		{"0532 12 345 67, 0532 1234 567, 0532 123 4567", "{{phone_1}}, {{phone_2}}, {{phone_3}}"},
		{"05" + hidden + "32 123 45 67, ０５３２ １２３ ４５ ６７", "{{phone_1}}, {{phone_2}}"},
		{"tel05321234567, 05321234567den, 30 532 123 45 67", "tel{{phone_1}}, {{phone_2}}den, 30 {{phone_3}}"},
		// Card, national ID and account numbers.
		{"4543" + nbsp + "1234" + nbsp + "5678" + nbsp + "9012, 4543–1234–5678–9012", "{{card_1}}, {{card_2}}"},
		{"4543  1234  5678  9012, 4543.1234.5678.9012, 4543 1234 5678 9012 100 kişi", "{{card_1}}, {{card_2}}, {{card_3}} 100 kişi"},
		{"3782 822463 10005", "{{card_1}}"},
		{"123 456 789 01, 1234567" + hidden + "8901", "{{national_id_1}}, {{national_id_2}}"},
		{"TR33 0006 1005 1978 6457 8413 26, TR330006100519786457841326", "{{iban_1}}, {{iban_2}}"},
		{"tr33" + nbsp + "0006" + nbsp + "1005 1978 6457 8413 26'ya", "{{iban_1}}'ya"},
		{"IBAN: 33 0006 1005 1978 6457 8413 26", "IBAN: {{iban_1}}"},
		{"DE89 3704 0044 0532 0130 00, GB82WEST12345698765432", "{{iban_1}}, {{iban_2}}"},
		{"AB12 GIFT SHOE SALE", "{{coupon_1}} GIFT SHOE SALE"},
		// Links, addresses and codes.
		{"ali＠example.com, WWW.Example.com/a" + hidden + "b", "{{email_1}}, {{link_1}}"},
		{"kampanya—example.com", "kampanya—{{link_1}}"},
		{"ＹＡＺ２０ koduyla, kod: „bahar“, YAZ–20 kodu", "{{coupon_1}} koduyla, kod: „{{coupon_2}}“, {{coupon_3}} kodu"},
		// A value inside of a link or code.
		{"site.com/abonelik?email=ali@example.com", "{{link_1}}"},
		{"example.com/?next=https://shop.example.com/yaz ve example.com:8080/a", "{{link_1}} ve {{link_2}}"},
		{`kupon: "www.site.com", kod: 'example.com', kod: "a@example.com", kod: "yaz%20"`, `kupon: "{{coupon_1}}", kod: '{{coupon_2}}', kod: "{{coupon_3}}", kod: "{{coupon_4}}"`},
		{"ali@example.com/x, 3٪\u0345.co", "{{email_1}}/x, {{discount_1}}{{link_1}}"},
		// A code or name next to an amount.
		{"Kod: YAZ20 500 TL indirim", "Kod: {{coupon_1}} {{amount_1}} indirim"},
		{"YAZ20 ile 500 TL, SAVE20 500 TL off, YAZ20 - 500 TL", "{{coupon_1}} ile {{amount_1}}, {{coupon_2}} {{amount_2}} off, {{coupon_3}} - {{amount_3}}"},
		{"Kod: BAHAR10 — 250 TL, A101 500 TL, Galaxy S24 500 TL", "Kod: {{coupon_1}} — {{amount_1}}, {{coupon_2}} {{amount_2}}, Galaxy S24 {{amount_3}}"},
		{"YAZ20 500 $", "{{coupon_1}} {{currency_1}}"},
		// Ranges.
		{"%20 - 30 indirim, yüzde 20 - 30 arası, %20 ile 30 arası", "{{discount_1}} indirim, {{discount_2}} arası, {{discount_3}} arası"},
		{"%20 - 30.08.2026, %20 - 30 Ağustos", "{{discount_1}} - 30.08.2026, {{discount_2}} - 30 Ağustos"},
		{"₺500-1000 arası, ₺500 - 1.000", "{{amount_1}} arası, {{amount_2}}"},
		// Not values.
		{"21.12.2026 14:30, 3 yüzden fazla, 5 kişi", "21.12.2026 14:30, 3 yüzden fazla, 5 kişi"},
		{"05.12.2026 100 kişi, son 30 gün 2 500 kişi", "05.12.2026 100 kişi, son 30 gün 2 500 kişi"},
	} {
		got := Mask(test.text)
		if got.Text != test.masked {
			t.Errorf("Mask(%q)\n got %q\nwant %q", test.text, got.Text, test.masked)
		}
		if filled := Fill(got.Text, got.Tokens); filled != test.text {
			t.Errorf("Fill gives %q for %q", filled, test.text)
		}
	}
}

func TestUnclearAmounts(t *testing.T) {
	for text, want := range map[string]string{
		"over 1234 500 TL":            "1234 500 TL",
		"iki bin 500 TL üzeri":        "bin 500 TL",
		"İKİ BİN 500 TL":              "BİN 500 TL",
		"2\u00a0bin,500 TL":           "2\u00a0bin,500 TL",
		"over 2. 500 TL":              "2. 500 TL",
		"over 2_500 TL":               "2_500 TL",
		"over 1.500 000 TL":           "1.500 000 TL",
		"2\n500 TL":                   "2\n500 TL",
		"500 TL 50 kuruş":             "500 TL 50",
		"₺1 5000":                     "₺1 5000",
		"₺5 bin 50":                   "₺5 bin 50",
		"500 TL bin":                  "500 TL bin",
		"₺5 k, 1234 500 TL 3":         "₺5 k|1234 500 TL 3",
		"2 500 TL, 2 bin 500 TL":      "",
		"3 ürün 500 TL, 3x500 TL":     "",
		"31.12.2026. 500 TL indirim":  "",
		"1. 50 TL, 500 TL Bingöl":     "",
		"%20 500 TL 30% ve ₺5 binden": "",
		"1.500.50 TL":                 "1.500.50 TL",
		"0,500 TL üzeri":              "0,500 TL",
		"1,250 milyon TL":             "1,250 milyon TL",
		"₺500 100 kişiye":             "₺500 100",
		"₺500 100 müşterimize":        "₺500 100",
		"₺5 bin 500 kişiye":           "₺5 bin 500",
		"₺1 5000 kişiye":              "₺1 5000",
		"en az2 500 TL":               "2 500 TL",
		"EN AZ2 500 TL":               "2 500 TL",
		"1234" + strings.Repeat(" ", 200) + strings.Repeat("\u200b", 200) + "500 TL": "1234" + strings.Repeat(" ", 200) + "500 TL",
		"₺1 500 üzeri, ₺1 500, ₺1 500":                                               "",
		"500 TL 3 gün geçerli":                                                       "",
		"500 TL 14 Şubat'a kadar":                                                    "",
		"500 TL 3 bin kişiye":                                                        "",
		"500 TL 3 taksit, ₺500 2 ay":                                                 "",
		"500 TL 14.02.2027 100-200 TL":                                               "",
		"1 Ocak 2027 500 TL":                                                         "",
		"31.12.2026 500 TL":                                                          "",
		"Galaxy S24 500 TL":                                                          "",
		"Kod: YAZ20 500 TL":                                                          "",
		"500 TL. 3 gün, 500 TL'm":                                                    "",
		"500 TL\n3 gün geçerli":                                                      "",
		"Kabin 500 TL, 500 TL kupon":                                                 "",
	} {
		if got := strings.Join(Mask(text).UnclearAmounts(), "|"); got != want {
			t.Errorf("UnclearAmounts(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestEqual(t *testing.T) {
	tests := []struct {
		kind Kind
		a, b string
		want bool
	}{
		{Discount, "%30", "30 %", true}, {Discount, "%30", "%3", false}, {Discount, "%20-30", "%2030", false},
		{Amount, "1.500 TL", "₺1500", true}, {Amount, "5 bin TL", "5 TL", false},
		{Discount, "%20 ile 30", "%20-30", true}, {Phone, "0532 123 45 67", "+905321234567", true}, {Coupon, "YAZ20", "yaz20", false},
		{Amount, "2 bin 500 TL", "2.500 Türk Lirası", true}, {Discount, "%20–30", "％20-30", true}, {Phone, "0532 123 45 67", "+90 (532)\u00a0123–45–67", true},
		{IBAN, "TR33 0006 1005 1978 6457 8413 26", "tr330006100519786457841326", true},
	}
	for _, test := range tests {
		if got := Equal(Token{Kind: test.kind, Value: test.a}, Token{Kind: test.kind, Value: test.b}); got != test.want {
			t.Errorf("Equal(%q, %q) = %v", test.a, test.b, got)
		}
	}
}

// check returns what is wrong with the masking of a text.
func check(text string) string {
	plain := withoutBraces(text)
	last := 0
	for _, s := range detect(plain) {
		if s.start < last || s.end <= s.start || s.end > len(plain) {
			return "the values overlap"
		}
		last = s.end
	}
	masked := Mask(text)
	if Fill(masked.Text, masked.Tokens) != plain {
		return "the text is not restored"
	}
	masked.UnclearAmounts()
	for _, t := range masked.Tokens {
		canonical(t.Kind, t.Value)
	}
	return ""
}

func FuzzMask(f *testing.F) {
	for _, text := range []string{
		"site.com/abonelik?email=ali@example.com", `kupon: "www.site.com"`, `kod: 'example.com'`, `kod: "a@example.com"`,
		"example.com/?next=https://shop.example.com/yaz", "3٪\u0345.co", "Kod: YAZ20 500 TL indirim", "₺500 100 kişiye, ₺5 bin 500", "1.500.50 TL",
		"2\u00a0500 TL — %20–30, yüzde 20 - 30", "+90 (532) 123 45 67 4543 1234 5678 9012 100", "TR33 0006 1005 1978 6457 8413 26",
		"{{first_name}} {{{{city}} {{%10}} site.com/{{city}}", "\xff5\xf000 TL", "５００ ＴＬ \u200b\r\n 3",
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if problem := check(text); problem != "" {
			t.Errorf("%s: %q", problem, text)
		}
	})
}

// Long texts of one repeated part are the slowest.
func FuzzMaskIsFast(f *testing.F) {
	for _, part := range []string{"₺5 ", "1", "1 ", "5 bin ", "A1", "a.", "kod SMS ", "%20 - 30 ", "0532 ", "TR", "YAZ20 500 TL ", "5 bin 500 TL 3 ", "a@", "www.", "\u200b", "{{city}}", "AB12 "} {
		f.Add(part)
	}
	f.Fuzz(func(t *testing.T, part string) {
		if part == "" {
			return
		}
		text := strings.Repeat(part, 4000/utf8.RuneCountInString(part)+1)
		start := time.Now()
		if problem := check(text); problem != "" {
			t.Errorf("%s: %q repeated", problem, part)
		}
		// It takes less than 0.1 s, but up to 100 times longer in "make test", with the
		// race detector and other tests at the same time.
		if took := time.Since(start); took > time.Minute {
			t.Errorf("%q repeated took %s", part, took)
		}
	})
}
