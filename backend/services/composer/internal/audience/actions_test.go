package audience

import (
	"slices"
	"strings"
	"testing"
)

func TestReadActions(t *testing.T) {
	const (
		cart, bought, nothing = AddedToCart, Purchased, NotPurchased
		abandoned             = cart + " " + nothing
	)
	for brief, want := range map[string]string{
		"istanbulda yaşayan ve sepete ürün ekleyip almayanlara son 30 gün için": abandoned,
		"SEPETE ÜRÜN EKLEYİP ALMAYANLARA":                                       abandoned,
		"sepete ürün eklemiş ama almamış müşteriler":                            abandoned,
		"sepetine ürün ekledi ama almadı":                                       abandoned,
		"sepete ürün atıp satın almayan":                                        abandoned,
		"sepete ekleyip sipariş vermeyen":                                       abandoned,
		"sepetini terk edenler":                                                 abandoned,
		"sepetinde ürün bırakanlara":                                            abandoned,
		"sepetindeki ürünü almayanlar":                                          abandoned,
		"sepete ekleyen ama almaktan vazgeçenler":                               abandoned,
		"sepete ürün ekleyenler":                                                cart,
		"sepetinde ürün olan müşteriler":                                        cart,
		"sepete ürün eklemeyenler":                                              NotAdded,
		"alışveriş yapmayanlar":                                                 nothing,
		"alışverişini yarım bırakanlar":                                         nothing,
		"siparişi olmayan kullanıcılar":                                         nothing,
		"son 30 günde almayanlara":                                              nothing,
		"alışveriş yapan müşteriler":                                            bought,
		"daha önce alışveriş yapmış ama son 30 günde yapmamış":                  bought + " " + nothing,
		"ürün alanlara":                                                         bought,
		"People who added something to their cart but didnt buy":                abandoned,
		"People who added to cart but did not complete their order":             abandoned,
		"Customers who abandoned their cart":                                    abandoned,
		"People who left items in their cart":                                   abandoned,
		"People with something in their cart":                                   cart,
		"People who did not add anything to their cart":                         NotAdded,
		"People who bought nothing":                                             nothing,
		"Customers without a purchase":                                          nothing,
		"Customers who ordered":                                                 bought,
	} {
		var kinds []string
		for _, action := range ReadActions(brief).Actions {
			kinds = append(kinds, action.Kind)
		}
		if got := strings.Join(slices.Compact(kinds), " "); got != want {
			t.Errorf("ReadActions(%q) = %s, want %s", brief, got, want)
		}
	}
}

// These are about the offer or the messages. Taking them for a condition would
// reject a correct answer of the model.
func TestOffersAndMessagesAreNotActions(t *testing.T) {
	for _, brief := range []string{
		"Ankara'daki müşterilere alışverişini tamamla yaz",
		"Ankara'daki müşterilere sepetindeki ürünler seni bekliyor de",
		"Sepetini tamamla mesajı gönder",
		"Bir sonraki alışverişlerinde geçerli kupon ver",
		"İlk siparişine özel indirim, sepette {{discount_1}} indirim",
		"{{amount_1}} üzeri alışverişlerde kargo bedava",
		"Alışveriş yapsınlar diye 1 alana 1 bedava",
		"Mesaj almayan müşterilere gönder",
		"İndirim almayanlara gönder",
		"En çok satın alınan ürünleri duyur",
		"Tell people in Ankara to complete their purchase",
		"Tell people in Ankara about the items in their cart",
		"Tell people that your cart is waiting",
		"Remind them of the items left in the cart",
		"Tell customers in Ankara they left something in their cart",
		"Free shipping for customers in Ankara on orders over {{amount_1}}",
		"Buy one get one free for people in Ankara, buy now",
	} {
		if got := ReadActions(brief).Actions; len(got) > 0 {
			t.Errorf("ReadActions(%q) = %+v", brief, got)
		}
	}
}

func TestPeriods(t *testing.T) {
	for brief, want := range map[string]string{
		"sepete ürün ekleyip almayanlara son 30 gün için":                      PeriodOfAudience,
		"sepete ürün ekleyip almayanlara 30 gün için":                          PeriodOfAudience,
		"30 gün içinde sepete ürün ekleyip almayanlara {{discount_1}} indirim": PeriodOfAudience,
		"{{discount_1}} indirim 30 gün içinde sepete ekleyip almayanlara":      PeriodOfAudience,
		"30 gündür alışveriş yapmayanlar":                                      PeriodOfAudience,
		"almayanlara son 30 gün {{discount_1}} indirim":                        PeriodOfAudience,
		"People who did not buy in 30 days {{discount_1}} off":                 PeriodOfAudience,
		"People who bought nothing 30 days":                                    PeriodOfAudience,
		"people who bought in the last thirty days":                            PeriodOfAudience,
		"almayanlara indirim, 3 gün geçerli":                                   PeriodOfOffer,
		"almayanlara indirim, 30 gün iade":                                     PeriodOfOffer,
		"almayanlara indirim, son 3 gün geçerli":                               PeriodOfOffer,
		"{{discount_1}} off, valid for 30 days, to people who bought nothing":  PeriodOfOffer,
		"People who bought nothing get {{discount_1}} off for 30 days":         PeriodOfOffer,
		"Ankara'daki müşterilere 3 gün {{discount_1}} indirim":                 PeriodOfOffer,
		"almayanlara 30 gün {{discount_1}} indirim":                            PeriodUnclear,
		"almayanlara 30 gün içinde {{discount_1}} indirim":                     PeriodUnclear,
		"almayanlara indirim gönder. 30 gün.":                                  PeriodUnclear,
		"2026 yılında alışveriş yapanlar":                                      PeriodOfAudience,
		"2026da sepete ürün ekleyenler":                                        PeriodOfAudience,
		"2026 yılı içinde alışveriş yapmayanlar":                               PeriodOfAudience,
		"people who bought nothing during 2026":                                PeriodOfAudience,
		"Ankara'daki müşterilere 2026'da geçerli {{discount_1}} indirim":       PeriodOfOffer,
		"almayanlara 2026'da {{discount_1}} indirim":                           PeriodUnclear,
		"Mart 2026'da alışveriş yapanlar":                                      PeriodUnsupported,
		"people who bought something in 2026 or 2025":                          PeriodUnsupported,
		"30 gün önce sepete ürün ekleyenler":                                   PeriodUnsupported,
		"30 günden fazla alışveriş yapmayanlar":                                PeriodUnsupported,
		"People who bought something 30 days ago":                              PeriodUnsupported,
		"People who bought nothing for more than 30 days":                      PeriodUnsupported,
	} {
		got := ReadActions(brief).Periods()
		if len(got) != 1 || got[0].About != want {
			t.Errorf("Periods(%q) = %+v, want %s", brief, got, want)
		}
	}
	for _, brief := range []string{"geçen ay almayanlar", "3 ayakkabı alanlar", "people who bought last month"} {
		if got := ReadActions(brief).Periods(); len(got) > 0 {
			t.Errorf("Periods(%q) = %+v", brief, got)
		}
	}
}
