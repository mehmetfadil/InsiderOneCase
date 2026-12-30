package masking

import (
	"strings"
	"testing"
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
	} {
		if got, err := ParseLira(value); err != nil || got != want {
			t.Errorf("ParseLira(%q) = %d, %v; want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"100-200 TL", "TL", "99999999999 TL"} {
		if got, err := ParseLira(value); err == nil {
			t.Errorf("ParseLira(%q) = %d, want an error", value, got)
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
		{Phone, "0532 123 45 67", "+905321234567", true}, {Coupon, "YAZ20", "yaz20", false},
	}
	for _, test := range tests {
		if got := Equal(Token{Kind: test.kind, Value: test.a}, Token{Kind: test.kind, Value: test.b}); got != test.want {
			t.Errorf("Equal(%q, %q) = %v", test.a, test.b, got)
		}
	}
}
