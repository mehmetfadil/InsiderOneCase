package drafting

import (
	"context"
	"strings"
	"testing"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

func TestFindRequests(t *testing.T) {
	for text, want := range map[string]string{ // the expected quote, or nothing
		"Only email, no SMS: remind customers":                    "Only email|no SMS",
		"müşterilere sadece SMS ile %20 indirim gönder":           "sadece SMS ile",
		"SMS gönderme, sadece e-posta":                            "SMS gönderme|sadece e-posta",
		"e-posta istemiyorum":                                     "e-posta istemiyorum",
		"SMS yerine e-posta gönder":                               "SMS yerine",
		"Offer it by SMS or email":                                "by SMS or email",
		"Email customers in Ankara":                               "Email customers",
		"Send everyone a friendly text":                           "Send everyone a friendly text",
		"WhatsApp'tan gönder":                                     "WhatsApp'tan gönder",
		"Yarın saat 10'da gönder":                                 "Yarın saat 10'da gönder",
		"14 Şubat'ta gönder":                                      "14 Şubat'ta gönder",
		"Pazartesi günü müşterilere indirim gönder":               "Pazartesi günü müşterilere indirim gönder",
		"önce SMS, 2 gün sonra e-posta gönder":                    "SMS, 2 gün sonra e-posta",
		"send it on Monday":                                       "send it on Monday",
		"Send 20% off to people in Ankara and Izmir tomorrow":     "Send 20% off to people in Ankara and Izmir tomorrow",
		"Schedule it for Friday":                                  "Schedule it for Friday",
		"On Monday, send 20% off to people":                       "On Monday, send",
		"It should be sent tomorrow":                              "sent tomorrow",
		"bu hafta sonu gönder":                                    "bu hafta sonu gönder",
		"Herkese gönder yarın sabah":                              "gönder yarın sabah",
		"kampanyayı zamanla":                                      "zamanla",
		"Only the text matters, only email subject lines":         "",
		"Shorten only SMS":                                        "",
		"Offer 20% off, email only":                               "email only",
		"Shorten the SMS only":                                    "",
		"sadece SMS'i gönder":                                     "sadece SMS'i gönder",
		"Send only the SMS":                                       "Send only the SMS",
		"Send only the SMS text again":                            "",
		"SMS yeterli":                                             "SMS yeterli",
		"no email subject in capitals":                            "",
		"We do not want to send an SMS":                           "do not want to send an SMS",
		"Do not use SMS text in capitals":                         "",
		"Remove the SMS":                                          "Remove the SMS",
		"Remove the email signature":                              "",
		"SMS'siz olsun":                                           "SMS'siz",
		"SMS veya e-posta gönder":                                 "SMS veya e-posta gönder",
		"Offer 20% off via WhatsApp message":                      "via WhatsApp message",
		"Follow us on Instagram, contact us via WhatsApp":         "",
		"Send people a push notification":                         "Send people a push notification",
		"Call customers in Ankara":                                "Call customers",
		"Send the SMS to people in Ankara":                        "Send the SMS",
		"Send email subject ideas":                                "",
		"Offer 20% off by email":                                  "by email",
		"SMS ile haber ver":                                       "SMS ile",
		"bize e-posta ile ulaşın":                                 "",
		"SMS'i müşterilere gönder":                                "SMS'i müşterilere gönder",
		"müşterilere SMS at":                                      "SMS at",
		"Write an SMS for customers":                              "Write an SMS",
		"Write an SMS text for customers":                         "",
		"SMS kampanyası hazırla":                                  "SMS kampanyası",
		"SMS metni hazırla":                                       "SMS metni hazırla",
		"müşterilere bir SMS, 3 gün geçerli":                      "müşterilere bir SMS",
		"Send people a link in an email signature":                "",
		"SMS ve e-posta gönder":                                   "",
		"only by SMS and email":                                   "",
		"hem SMS hem e-posta gönder":                              "",
		"not only by SMS but also by email":                       "",
		"SMS kısa olsun":                                          "",
		"Sadece SMS'i kısalt":                                     "",
		"mention the code only in the email":                      "",
		"No emojis in the SMS":                                    "",
		"SMS'te link olmasın":                                     "",
		"indirim gönder, details at info@example.com":             "",
		"They can contact us by email":                            "",
		"yarına kadar geçerli indirim gönder":                     "",
		"bu hafta sonu indirim gönder":                            "",
		"14 Şubat'a özel indirim gönder":                          "",
		"yarın bitecek indirimi gönder":                           "",
		"cuma günü geçerli indirim gönder":                        "",
		"Send 20% off, valid until tomorrow":                      "",
		"Tell everyone that our sale starts on Friday":            "",
		"Send people a reminder that our sale starts on Friday":   "",
		"son 30 günde sepete ürün ekleyip almayanlara indirim at": "",
		"en fazla 100 kişiye gönder":                              "en fazla 100 kişiye",
		"send to at most 100 people":                              "at most 100 people",
		"ilk 100 kişiye":                                          "ilk 100 kişiye",
		"100 müşteriye indirim yap":                               "100 müşteriye",
		"100 kişiye kadar gönder":                                 "100 kişiye kadar",
		"yüz kişiye gönder":                                       "yüz kişiye gönder",
		"100 kişiyi geçmesin":                                     "100 kişiyi geçmesin",
		"100 kişiyle sınırla":                                     "100 kişiyle sınırla",
		"100 kişiden fazlasına gönderme":                          "100 kişiden fazlasına gönderme",
		"kişi sayısını 100 ile sınırla":                           "kişi sayısını 100 ile sınırla",
		"rastgele 50 müşteri seç":                                 "rastgele 50 müşteri",
		"en fazla 100 sadık müşteriye":                            "en fazla 100 sadık müşteriye",
		"en fazla 2 sipariş veren 100 kişiye gönder":              "100 kişiye gönder",
		"Send 20% off to 100 customers in Ankara":                 "to 100 customers",
		"Offer 20% off to the first 100 people":                   "first 100 people",
		"Do not send it to more than 100 people":                  "not send it to more than 100 people",
		"Limit the audience to 100":                               "Limit the audience to 100",
		"Pick 50 random customers":                                "Pick 50 random customers",
		"Text a hundred people":                                   "Text a hundred people",
		"en fazla 2 sipariş verenler":                             "",
		"en fazla 2 sipariş veren müşterilere indirim yap":        "",
		"500 TL altı müşteriye indirim yap":                       "",
		"people with at most 2 orders":                            "",
		"customers who placed up to 5 orders":                     "",
		"100 people already bought this":                          "",
		"Tell customers that more than 100 people bought this":    "",
		"100 kişiye ulaştık, müşterilere indirim yap":             "",
		"100 kişi satın aldı":                                     "",
		"3 kişilik set için indirim":                              "",
		"ilk 100 siparişe özel indirim":                           "",
	} {
		found := findRequests(masking.Mask(text).Text, true)
		if got := strings.Join(found.all(), "|"); got != strings.ReplaceAll(strings.ReplaceAll(want, "20%", "{{discount_1}}"), "%20", "{{discount_1}}") {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	// In a follow-up, writing an SMS is a wish about the text.
	if got := findRequests("Write a new SMS", false); got.problem() != nil {
		t.Errorf("got %+v", got)
	}
}

// The clear wishes stop a brief although the model does not report them, and the
// others stop it because the model does.
func TestRequestsStopWhateverTheModelSays(t *testing.T) {
	silent := segmentJSON("conditions", ankara, "", "")
	for _, test := range []struct{ brief, answer, quote, message string }{
		{"Tell people in Ankara, only by email.", silent, "only by email", channelsMessage},
		{"Tell people in Ankara. Send it on Monday.", silent, "Send it on Monday", timeMessage},
		{"Ankara'da en fazla 100 kişiye gönder", silent, "en fazla 100 kişiye", peopleMessage},
		{"Tell people in Ankara, a tiny group.", reporting(silent, "people_wishes", "a tiny group"), "a tiny group", peopleMessage},
		{"Tell people in Ankara, no mobile stuff.", reporting(silent, "channel_wishes", "no mobile stuff"), "no mobile stuff", channelsMessage},
		{"Tell people in Ankara when the moon is full.", reporting(silent, "time_wishes", "when the moon is full"), "when the moon is full", timeMessage},
	} {
		_, err := ReadAudience(context.Background(), &scripted{answer: test.answer}, masking.Mask(test.brief), testNow)
		problem, ok := err.(*Problem)
		if !ok || problem.Kind != UnsupportedRequest || problem.Message != test.message || len(problem.Conditions) != 1 || problem.Conditions[0] != test.quote {
			t.Errorf("%q: got %+v", test.brief, err)
		}
	}
	for _, list := range []string{"channel_wishes", "time_wishes", "people_wishes"} {
		_, err := ReadAudience(context.Background(), &scripted{answer: strings.Replace(silent, `"`+list+`":[],`, "", 1)}, masking.Mask("Tell people in Ankara."), testNow)
		if outcome(t, err) != "invalid" {
			t.Errorf("without %s: got %v", list, err)
		}
	}
}

func TestFollowUpStopsAtWhatItCannotDo(t *testing.T) {
	current := Texts{SMS: "Hi", EmailSubject: "For you", EmailBody: "Hello"}
	changed := rewriteJSON(t, "changed", false, "", Texts{"Hey", "For you", "Hello"})
	for _, test := range []struct{ request, answer, want, quote string }{
		{"SMS gönderme, sadece e-posta", changed, UnsupportedRequest, "SMS gönderme"},
		{"Shorter, and send it tomorrow", changed, UnsupportedRequest, "send it tomorrow"},
		{"yüzde otuz yap", changed, UnclearAmount, "yüzde otuz"},
		{"Shorter, no mobile stuff", reporting(changed, "channel_wishes", "no mobile stuff"), UnsupportedRequest, "no mobile stuff"},
		{"Shorter and zorglu", reporting(changed, "not_understood", "zorglu"), NotUnderstood, "zorglu"},
	} {
		got, err := Rewrite(context.Background(), &scripted{answer: test.answer}, current, test.request, func(Texts) {})
		problem, ok := err.(*Problem)
		if !ok || problem.Kind != test.want || problem.Conditions[0] != test.quote || got.Changed {
			t.Errorf("%q: got %+v, %v", test.request, got, err)
		}
	}
}

func TestMockFollowUpDropsNothing(t *testing.T) {
	current := Texts{SMS: "Hi, 20% off", EmailSubject: "For you", EmailBody: "Get 20% off now"}
	for request, want := range map[string]string{ // what is not understood, or nothing
		"shorter and friendlier":                    "friendlier",
		"SMS'i kısalt, emoji ekle":                  "emoji ekle",
		"Make it 25% and use a new link":            "link",
		"Set the SMS to 35%":                        "SMS",
		"25% or 30%":                                "or 30%",
		"Make the email shorter":                    "email",
		"Make the SMS a bit shorter, please":        "",
		"Sadece SMS'i kısalt":                       "",
		"%25 yap ve YAZ20 kodunu ekle":              "",
		"Shorten it and send it to loyal customers": "",
	} {
		got, err := Rewrite(context.Background(), llm.Mock{}, current, request, func(Texts) {})
		if want == "" {
			if err != nil || !got.Changed {
				t.Errorf("%q: got %+v, %v", request, got, err)
			}
			continue
		}
		if problem, ok := err.(*Problem); !ok || problem.Kind != NotUnderstood || strings.Join(problem.Conditions, "|") != want || got.Changed {
			t.Errorf("%q: got %+v, %+v", request, got, err)
		}
	}
}
