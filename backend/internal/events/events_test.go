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
