package audience

import "testing"

func TestNeverWithoutAPeriod(t *testing.T) {
	for brief, want := range map[string]bool{
		"Offer 10% off to people who never bought anything.":                     true,
		"People who added to cart in the last 30 days but never bought anything": true,
		"People who in the last 30 days added to cart but never bought anything": true,
		"Never bought anything but added to cart in the last 30 days":            true,
		"Added to cart in the last 30 days, never ordered":                       true,
		"Added to cart in the last 30 days without ever buying":                  true,
		"Son 30 günde sepetine ürün ekleyip hiç alışveriş yapmayanlara":          true,
		"SON 30 GÜNDE SEPETİNE ÜRÜN EKLEYİP HİÇ ALIŞVERİŞ YAPMAYANLAR":           true,
		"Son 30 günde sepetine ürün ekleyen ama hiç bir ürün satın almayanlar":   true,
		"Geçen ay sepetine ürün ekleyip hiç sipariş vermeyenler":                 true,
		"Hiç alışveriş yapmayan ve son 30 günde sepetine ürün ekleyenler":        true,
		"Hiç alışveriş yapmayan müşterilere gönder. Son 7 gün!":                  true,
		"Son 30 günde sepetine ürün ekleyip hiçbir şey satın almayanlar":         true,
		"Son 30 günde sepetine ürün ekleyip hiçbir şey almayanlar":               true,
		"Son 30 günde sepete ürün ekleyen ama hiçbir alışveriş yapmayanlar":      true,
		"Added to cart in the last 30 days but bought nothing at all":            true,
		"Added to cart in the last 30 days but did not buy anything at all":      true,
		"Added to cart in the last 30 days and never bought anything":            true,
		"Sepetine son 30 günde ürün ekleyip hiç alışveriş yapmayanlar":           true,
		"Offer people who never bought anything a coupon, valid for 3 days":      true,
		"Hiç alışveriş yapmayanlara 7 gün içinde geçerli kupon gönder":           true,
		"Bugüne kadar hiç alışveriş yapmayanlar":                                 true,
		"🎉 Hiç alışveriş yapmayanlar":                                            true,
		"Son 30 günde sepetine ürün ekleyip alışveriş yapmayanlar":               false,
		"Added to cart but bought nothing in the last 30 days":                   false,
		"People who have not bought anything in the last 30 days":                false,
		"People who never bought anything in the last 30 days":                   false,
		"People who in the last 30 days never bought anything":                   false,
		"Son 30 günde hiç alışveriş yapmayanlara":                                false,
		"Son 30 günde mağazamızdan hiç alışveriş yapmayanlara":                   false,
		"Sepetine ürün ekleyip son 30 günde hiç alışveriş yapmayanlar":           false,
		"Geçen ay hiç alışveriş yapmayan müşterilere":                            false,
		"Son 30 günde alışveriş yapmayanlara hiç bekletmeden gönder":             false,
	} {
		if got := ReadNever(brief); got.Ever != want {
			t.Errorf("ReadNever(%q) = %+v", brief, got)
		}
	}
}

func TestNeverWithItsOwnPeriod(t *testing.T) {
	for brief, want := range map[string]string{
		"30 gündür hiç alışveriş yapmayanlara":                          "30 gündür",
		"3 aydır hiç sipariş vermeyenler":                               "3 aydır",
		"Bir yıldır hiç alışveriş yapmayanlar":                          "Bir yıldır",
		"30 gün içinde hiç alışveriş yapmayanlar":                       "30 gün içinde",
		"Son 30 günde İstanbul ve Ankara'da hiç alışveriş yapmayanlar":  "Son 30 günde",
		"🎉🎉 Son 30 günde hiçbir şey almayanlar":                         "Son 30 günde",
		"Ocak ayından beri hiç alışveriş yapmayanlar":                   "Ocak ayından beri",
		"Aylardır hiç alışveriş yapmayanlar":                            "Aylardır",
		"Sepetine ürün ekleyip son 30 günde hiç alışveriş yapmayanlar":  "son 30 günde",
		"People who never ordered within 30 days":                       "within 30 days",
		"People who never ordered for 30 days":                          "for 30 days",
		"People who never bought anything in 30 days":                   "in 30 days",
		"People who never bought anything in the last couple of months": "last couple of months",
		"People who never bought anything since January":                "since January",
		"People in Bursa who in the last 7 days never bought anything":  "last 7 days",
		"People who bought nothing at all in the last 30 days":          "last 30 days",
	} {
		if got := ReadNever(brief); got.Ever || got.Period != want || got.Phrase == "" {
			t.Errorf("ReadNever(%q) = %+v, want %q", brief, got, want)
		}
	}
}
