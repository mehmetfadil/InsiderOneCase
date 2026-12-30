// Package drafting asks the model for an audience and for messages, and checks
// every answer before anything else uses it.
package drafting

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// MaxInput is the longest accepted brief or follow-up, in characters.
const MaxInput = 4000

// Texts are the messages of a campaign.
type Texts struct {
	SMS          string `json:"sms"`
	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
}

// Problem is a result that needs the marketer to act. Retrying by itself would
// not help.
type Problem struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// The parts of the audience that the problem is about, in the words of the brief.
	Conditions []string `json:"conditions"`
	CanRetry   bool     `json:"can_retry"`
}

// Kinds of problems.
const (
	UnsupportedBrief     = "unsupported_brief"
	UnsupportedCondition = "unsupported_condition"
	UnsupportedRequest   = "unsupported_request" // a choice of channels or a sending time
	NotUnderstood        = "not_understood"
	UnsupportedCurrency  = "unsupported_currency"
	UnclearAmount        = "unclear_amount"
	MissingPeriod        = "missing_period"
	MissingComparison    = "missing_comparison"
	MissingCurrency      = "missing_currency"
	MissingAudience      = "missing_audience"
	RefusedByModel       = "refused"
	NoValidAnswer        = "invalid_answer"
	APIUnavailable       = "api_unavailable"
	APIRejected          = "api_rejected"
)

// Error leaves out the conditions, which quote the brief.
func (p *Problem) Error() string { return p.Kind }

// checkAmounts finds amounts that are not in lira or not complete. Claude would
// only see a token, so this has to happen before the call.
func checkAmounts(text masking.Masked) error {
	var amounts []string
	for _, t := range text.Tokens {
		if t.Kind == masking.Foreign {
			amounts = append(amounts, t.Value)
		}
	}
	if amounts != nil {
		return &Problem{
			Kind:       UnsupportedCurrency,
			Message:    "Only Turkish lira is supported. Give every amount in lira.",
			Conditions: amounts,
		}
	}
	if amounts = text.UnclearAmounts(); amounts != nil {
		return &Problem{
			Kind:       UnclearAmount,
			Message:    `It is not clear how much an amount is, for example because another number is next to it. Write the amount in digits, for example "2.500 TL", and put a word between it and any other number.`,
			Conditions: amounts,
		}
	}
	if amounts = text.InWords(); amounts != nil {
		return &Problem{
			Kind:       UnclearAmount,
			Message:    `A percentage or an amount is written in words, so it could get lost or change in the messages. Write it in digits, for example "30%" or "500 TL".`,
			Conditions: amounts,
		}
	}
	return nil
}

var kindNames = map[masking.Kind]string{
	masking.Discount:   "percentage",
	masking.Amount:     "amount of money in Turkish lira",
	masking.Foreign:    "amount of money in another currency",
	masking.Coupon:     "coupon code",
	masking.Phone:      "phone number",
	masking.Email:      "email address",
	masking.Link:       "link",
	masking.NationalID: "national ID number",
	masking.Card:       "card number",
	masking.IBAN:       "bank account number",
}

// tokenInput is all that the model learns about a value.
type tokenInput struct {
	Token  string `json:"token"`
	Type   string `json:"type"`
	Length int    `json:"length"`
	// Only for writing messages.
	SMS       need `json:"sms,omitempty"`
	EmailBody need `json:"email_body,omitempty"`
}

func describe(t masking.Token) tokenInput {
	return tokenInput{Token: t.Placeholder(), Type: kindNames[t.Kind], Length: utf8.RuneCountInString(t.Value)}
}

// encode writes the user message. It keeps characters such as & readable.
func encode(input any) (json.RawMessage, error) {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(input)
	return bytes.TrimSpace(b.Bytes()), err
}

// decode reads an answer strictly. Its errors do not repeat the answer, unlike
// those of encoding/json.
func decode(answer string, into any) error {
	invalid := llm.InvalidAnswer("The answer did not have the required form.")
	// PostgreSQL cannot store this character, and nobody can read it.
	if strings.Contains(answer, `\u0000`) || strings.ContainsRune(answer, 0) {
		return invalid
	}
	decoder := json.NewDecoder(strings.NewReader(answer))
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil {
		return invalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return invalid
	}
	return nil
}

// quotes fills in the parts of the brief that the model reports back.
func quotes(parts []string, tokens []masking.Token) ([]string, error) {
	filled := []string{}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || utf8.RuneCountInString(part) > 2*MaxInput || masking.FillPartial(part, tokens) != masking.Fill(part, tokens) {
			return nil, llm.InvalidAnswer("The answer quoted something that is not in the text.")
		}
		filled = append(filled, masking.Fill(part, tokens))
	}
	return filled, nil
}

func findToken(tokens []masking.Token, placeholder string) *masking.Token {
	for i := range tokens {
		if tokens[i].Placeholder() == placeholder {
			return &tokens[i]
		}
	}
	return nil
}
