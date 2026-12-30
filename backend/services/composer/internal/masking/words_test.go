package masking

import (
	"strings"
	"testing"
)

func TestInWords(t *testing.T) {
	for text, want := range map[string]string{
		"yüzde otuz indirim":             "yüzde otuz",
		"YÜZDE KIRK BEŞ İNDİRİM":         "YÜZDE KIRK BEŞ",
		"yüzde yirmiye varan":            "yüzde yirmiye",
		"thirty percent off":             "thirty percent",
		"twenty-five per cent off":       "twenty-five per cent",
		"beş yüz TL indirim":             "beş yüz TL",
		"İKİ BİN BEŞYÜZ TÜRK LİRASI":     "İKİ BİN BEŞYÜZ TÜRK LİRASI",
		"on bin liralık hediye":          "on bin lira",
		"five hundred lira off":          "five hundred lira",
		"elli euro indirim":              "elli euro",
		"yüzde yüz indirim":              "yüzde yüz",
		"%30 indirim ve 500 TL":          "",
		"yüzde yüz pamuk":                "",
		"hundred percent cotton":         "",
		"on ürün alana bir hediye":       "",
		"iki bin müşteri, yüz yüze":      "",
		"20% off on all two-piece items": "",
		"3'ten fazla, bin teşekkür":      "",
	} {
		if got := strings.Join(Mask(text).InWords(), "|"); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
