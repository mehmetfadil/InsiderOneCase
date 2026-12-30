package audience

import "testing"

func TestNeverBought(t *testing.T) {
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
		if got := NeverBought(brief); got != want {
			t.Errorf("NeverBought(%q) = %v", brief, got)
		}
	}
}
