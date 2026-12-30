package events

import "testing"

func TestParseConsentChanged(t *testing.T) {
	got, err := ParseConsentChanged([]byte(`{"user_id":7,"channel":"sms","granted":false,"version":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != 7 || got.Channel != ChannelSMS || *got.Granted || got.Version != 3 {
		t.Errorf("got %+v", got)
	}

	for name, body := range map[string]string{
		"not JSON":        `consent`,
		"wrong type":      `{"user_id":"7","channel":"sms","granted":true,"version":1}`,
		"no user":         `{"channel":"sms","granted":true,"version":1}`,
		"unknown channel": `{"user_id":7,"channel":"fax","granted":true,"version":1}`,
		"no granted":      `{"user_id":7,"channel":"sms","version":1}`,
		"no version":      `{"user_id":7,"channel":"sms","granted":true}`,
	} {
		if _, err := ParseConsentChanged([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseMessageApproved(t *testing.T) {
	for _, body := range []string{
		`{"campaign_id":1,"user_id":7,"channel":"sms","recipient":"+905","body":"Hi"}`,
		`{"campaign_id":1,"user_id":7,"channel":"email","recipient":"a@b.c","subject":"S","body":"Hi"}`,
	} {
		if e, err := ParseMessageApproved([]byte(body)); err != nil || e.CampaignID != 1 || e.UserID != 7 || e.Body != "Hi" {
			t.Errorf("got %+v, %v", e, err)
		}
	}

	for name, body := range map[string]string{
		"not JSON":                `message`,
		"no campaign":             `{"user_id":7,"channel":"sms","recipient":"+905","body":"Hi"}`,
		"no user":                 `{"campaign_id":1,"channel":"sms","recipient":"+905","body":"Hi"}`,
		"unknown channel":         `{"campaign_id":1,"user_id":7,"channel":"fax","recipient":"+905","body":"Hi"}`,
		"no recipient":            `{"campaign_id":1,"user_id":7,"channel":"sms","body":"Hi"}`,
		"no body":                 `{"campaign_id":1,"user_id":7,"channel":"sms","recipient":"+905"}`,
		"email without a subject": `{"campaign_id":1,"user_id":7,"channel":"email","recipient":"a@b.c","body":"Hi"}`,
		"SMS with a subject":      `{"campaign_id":1,"user_id":7,"channel":"sms","recipient":"+905","subject":"S","body":"Hi"}`,
		"null character":          `{"campaign_id":1,"user_id":7,"channel":"sms","recipient":"+905","body":"H\u0000i"}`,
	} {
		if _, err := ParseMessageApproved([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
