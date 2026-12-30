package drafting

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// Limits in characters, after personalization.
const (
	SMSLimit          = 160
	EmailSubjectLimit = 80
	maxBody           = 5000
)

// LineBreaks is every character that Unicode treats as the end of a line. An
// email subject is a header and must not have one.
const LineBreaks = "\n\r\v\f\u0085\u2028\u2029"

// need says whether a text has to contain a token.
type need string

const (
	required need = "required"
	optional need = "optional"
	never    need = "never"
)

type tokenNeed struct {
	masking.Token
	sms, subject, body need
}

// needs applies the rules for the values of a brief: discounts, prices and
// coupons belong in both messages, contact details only have to be in the email.
func needs(tokens []masking.Token) []tokenNeed {
	var result []tokenNeed
	for _, t := range tokens {
		n := tokenNeed{t, required, optional, required}
		switch {
		case t.Role != masking.RoleOffer:
			n.sms, n.subject, n.body = never, never, never
		case !InBothMessages(t.Kind):
			n.sms = optional
		}
		result = append(result, n)
	}
	return result
}

// InBothMessages reports whether an offer of this kind has to be in the SMS too.
func InBothMessages(kind masking.Kind) bool {
	return kind == masking.Discount || kind == masking.Amount || kind == masking.Coupon
}

// Write asks for the messages of a brief whose audience is known. Meanwhile it
// calls received with the filled-in texts so far, which are not checked yet.
func Write(ctx context.Context, client llm.Client, brief masking.Masked, received func(Texts)) (Texts, error) {
	rules := needs(brief.Tokens)
	tokens := []tokenInput{}
	for _, n := range rules {
		t := describe(n.Token)
		t.SMS, t.EmailBody = n.sms, n.body
		tokens = append(tokens, t)
	}
	input, err := encode(map[string]any{"brief": brief.Text, "tokens": tokens})
	if err != nil {
		return Texts{}, err
	}
	text, err := client.Complete(ctx, llm.Request{
		Task: llm.TaskWrite, System: writePrompt, Input: input, Schema: writeSchema,
	}, func(soFar string) { received(partialTexts(partialStrings(soFar), brief.Tokens)) })
	if err != nil {
		return Texts{}, err
	}
	var answer Texts
	if err := decode(text, &answer); err != nil {
		return Texts{}, err
	}
	if err := checkTexts(answer, rules, brief.Text); err != nil {
		return Texts{}, err
	}
	return fill(answer, brief.Tokens), nil
}

// Rewritten is the result of a follow-up.
type Rewritten struct {
	Texts Texts
	// Changed is false if every text stayed the same.
	Changed bool
	// AudienceChangeRefused means that the follow-up asked for other recipients.
	AudienceChangeRefused bool
	IgnoredParts          []string
}

type rewriteAnswer struct {
	Result                  string   `json:"result"`
	AudienceChangeRequested bool     `json:"audience_change_requested"`
	IgnoredParts            []string `json:"ignored_parts"`
	ChannelWishes           []string `json:"channel_wishes"`
	TimeWishes              []string `json:"time_wishes"`
	NotUnderstood           []string `json:"not_understood"`
	TokenUse                []struct {
		Token        string `json:"token"`
		SMS          bool   `json:"sms"`
		EmailSubject bool   `json:"email_subject"`
		EmailBody    bool   `json:"email_body"`
	} `json:"token_use"`
	Texts
}

// Rewrite asks for changed messages. The model sees the current ones, which the
// marketer may have edited, and the request, all masked. It cannot change the
// audience, because its answer has no place for one.
func Rewrite(ctx context.Context, client llm.Client, current Texts, request string, received func(Texts)) (Rewritten, error) {
	masker := masking.Masker{Reuse: true}
	masked := Texts{SMS: masker.Mask(current.SMS), EmailSubject: masker.Mask(current.EmailSubject), EmailBody: masker.Mask(current.EmailBody)}
	inTexts := len(masker.Tokens)
	maskedRequest := masker.Mask(request)
	if err := checkAmounts(masking.Mask(request)); err != nil {
		return Rewritten{Texts: current}, err
	}
	whole := masking.Masked{Text: maskedRequest, Tokens: masker.Tokens}
	// The clear ones are found before the call.
	if wishes, err := readRequests(whole, false, nil, nil, nil); err != nil {
		return Rewritten{}, err
	} else if problem := wishes.problem(); problem != nil {
		return Rewritten{Texts: current}, problem
	}

	tokens := []tokenInput{}
	for _, t := range masker.Tokens {
		tokens = append(tokens, describe(t))
	}
	input, err := encode(map[string]any{
		"sms": masked.SMS, "email_subject": masked.EmailSubject, "email_body": masked.EmailBody,
		"request": maskedRequest, "tokens": tokens,
	})
	if err != nil {
		return Rewritten{}, err
	}
	text, err := client.Complete(ctx, llm.Request{
		Task: llm.TaskRewrite, System: rewritePrompt, Input: input, Schema: rewriteSchema,
	}, func(soFar string) {
		if fields := partialStrings(soFar); fields["result"] == "changed" {
			received(partialTexts(fields, masker.Tokens))
		}
	})
	if err != nil {
		return Rewritten{}, err
	}
	var answer rewriteAnswer
	if err := decode(text, &answer); err != nil {
		return Rewritten{}, err
	}

	result := Rewritten{Texts: current, AudienceChangeRefused: answer.AudienceChangeRequested}
	if result.IgnoredParts, err = quotes(answer.IgnoredParts, masker.Tokens); err != nil {
		return Rewritten{}, err
	}
	if answer.ChannelWishes == nil || answer.TimeWishes == nil || answer.NotUnderstood == nil {
		return Rewritten{}, llm.InvalidAnswer("The answer did not have the required form.")
	}
	wishes, err := readRequests(whole, false, answer.ChannelWishes, answer.TimeWishes, nil)
	if err != nil {
		return Rewritten{}, err
	}
	if problem := wishes.problem(); problem != nil {
		return result, problem
	}
	notUnderstood, err := quotes(answer.NotUnderstood, masker.Tokens)
	if err != nil {
		return Rewritten{}, err
	}
	if len(notUnderstood) > 0 {
		return result, &Problem{
			Kind:       NotUnderstood,
			Message:    "A part of this was not understood, so the messages stay as they are. Write that part in other words, or leave it out.",
			Conditions: notUnderstood,
		}
	}
	switch answer.Result {
	case "changed":
	case "unchanged":
		return result, nil
	case "unrelated":
		return result, &Problem{Kind: UnsupportedBrief, Message: "This is not about the messages, so nothing was changed."}
	case "not_understood":
		return result, &Problem{
			Kind:    NotUnderstood,
			Message: `It is not clear what to change, so the messages stay as they are. Write it in other words, for example "make the SMS shorter" or "make it 25%".`,
		}
	default:
		return Rewritten{}, llm.InvalidAnswer("The answer did not have the required form.")
	}

	var rules []tokenNeed
	for _, use := range answer.TokenUse {
		token := findToken(masker.Tokens, use.Token)
		if token == nil || slices.ContainsFunc(rules, func(n tokenNeed) bool { return n.Name == token.Name }) {
			return Rewritten{}, llm.InvalidAnswer("The answer named a value that is not in the texts, or one twice.")
		}
		rules = append(rules, tokenNeed{*token, needIf(use.SMS), needIf(use.EmailSubject), needIf(use.EmailBody)})
	}
	if len(rules) != len(masker.Tokens) {
		return Rewritten{}, llm.InvalidAnswer("The answer did not say what every value is for.")
	}
	for _, t := range masker.Tokens[inTexts:] {
		if !t.Kind.Identifies() {
			continue
		}
		i := slices.IndexFunc(rules, func(n tokenNeed) bool { return n.Name == t.Name })
		rules[i].sms, rules[i].subject, rules[i].body = never, never, never
	}
	source := strings.Join([]string{masked.SMS, masked.EmailSubject, masked.EmailBody, maskedRequest}, "\n")
	if err := checkTexts(answer.Texts, rules, source); err != nil {
		return Rewritten{}, err
	}
	// Unchanged if the model only repeated what it got.
	if answer.Texts != masked {
		result.Texts, result.Changed = fill(answer.Texts, masker.Tokens), true
	}
	return result, nil
}

func needIf(used bool) need {
	if used {
		return required
	}
	return never
}

func fill(t Texts, tokens []masking.Token) Texts {
	return Texts{
		SMS:          masking.Fill(t.SMS, tokens),
		EmailSubject: masking.Fill(t.EmailSubject, tokens),
		EmailBody:    masking.Fill(t.EmailBody, tokens),
	}
}

var (
	numbers  = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	digits   = regexp.MustCompile(`\p{Nd}+`)
	variable = regexp.MustCompile(`\{\{(?:` + strings.Join(masking.Variables, "|") + `)\}\}`)

	signBefore   = regexp.MustCompile(`(?i)(?:[%$€£₺]|\b(?:TL|TRY|USD|EUR|y[üu]zde|percent))[\s\p{Z}]*$`)
	signAfter    = regexp.MustCompile(`(?i)^[\s\p{Z}]*(?:[%$€£₺]|(?:TL|TRY|USD|EUR|percent|per cent|y[üu]zde)\b|(?:t[üu]rk )?l[iİı]ra|dolar|dollar|euro)`)
	attached     = regexp.MustCompile(`^(?:[\p{L}\p{N}_]|['’\-]\p{L})`)
	attachedHead = regexp.MustCompile(`[\p{L}\p{N}_]$`)
)

// checkTexts enforces the rules for messages while the values are still tokens.
// source is the masked text the model worked from.
func checkTexts(t Texts, rules []tokenNeed, source string) error {
	for _, field := range []struct {
		name, text string
		limit      int
		need       func(tokenNeed) need
	}{
		{"SMS", t.SMS, SMSLimit, func(n tokenNeed) need { return n.sms }},
		{"email subject", t.EmailSubject, EmailSubjectLimit, func(n tokenNeed) need { return n.subject }},
		{"email body", t.EmailBody, maxBody, func(n tokenNeed) need { return n.body }},
	} {
		if reason := checkText(field.text, field.limit, rules, field.need, source); reason != "" {
			return llm.InvalidAnswer("The " + field.name + " " + reason + ".")
		}
	}
	if strings.ContainsAny(t.EmailSubject, LineBreaks) {
		return llm.InvalidAnswer("The email subject had more than one line.")
	}
	return nil
}

// checkText returns what is wrong with a text, without quoting it.
func checkText(text string, limit int, rules []tokenNeed, need func(tokenNeed) need, source string) string {
	if strings.TrimSpace(text) == "" {
		return "was empty"
	}

	// What is left without tokens and variables is what the model wrote itself.
	own := variable.ReplaceAllString(text, "•")
	for _, rule := range rules {
		placeholder := rule.Placeholder()
		present := strings.Contains(text, placeholder)
		if need(rule) == required && !present {
			return "left out a value: " + kindNames[rule.Kind]
		}
		if need(rule) == never && present {
			return "contained a value that does not belong in it: " + kindNames[rule.Kind]
		}
		if !present {
			continue
		}
		for _, at := range regexp.MustCompile(regexp.QuoteMeta(placeholder)).FindAllStringIndex(text, -1) {
			before, after := text[:at[0]], text[at[1]:]
			if attached.MatchString(after) || attachedHead.MatchString(before) {
				return "attached letters to a value"
			}
			hasSign := rule.Kind == masking.Discount || rule.Kind == masking.Amount || rule.Kind == masking.Foreign
			if hasSign && (signBefore.MatchString(before) || signAfter.MatchString(after)) {
				return "had a second percent sign or currency next to a value"
			}
		}
		own = strings.ReplaceAll(own, placeholder, "•")
	}
	if strings.ContainsAny(own, "{}") {
		return "contained an unknown variable"
	}

	allowed := digits.FindAllString(masking.Placeholder.ReplaceAllString(source, "•"), -1)
	for _, number := range digits.FindAllString(own, -1) {
		if !slices.Contains(allowed, number) {
			return "contained a number that is not in the brief"
		}
	}
	for _, found := range masking.Find(own) {
		if !strings.Contains(source, found.Value) {
			return "contained a value that is not in the brief: " + kindNames[found.Kind]
		}
	}

	// Whoever has the shortest name would still get too much. Names that make
	// it too long are listed for the marketer instead.
	shortest := variable.ReplaceAllString(text, "")
	for _, rule := range rules {
		shortest = strings.ReplaceAll(shortest, rule.Placeholder(), rule.Value)
	}
	if utf8.RuneCountInString(shortest) > limit {
		return "was too long"
	}
	return ""
}

func partialTexts(fields map[string]string, tokens []masking.Token) Texts {
	return Texts{
		SMS:          masking.FillPartial(fields["sms"], tokens),
		EmailSubject: masking.FillPartial(fields["email_subject"], tokens),
		EmailBody:    masking.FillPartial(fields["email_body"], tokens),
	}
}

// partialStrings reads the string fields of a JSON object that is still being
// received. The last one may be incomplete.
func partialStrings(soFar string) map[string]string {
	fields := map[string]string{}
	decoder := json.NewDecoder(strings.NewReader(soFar))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return fields
	}
	for {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return fields
		}
		start := decoder.InputOffset()
		var value any
		err = decoder.Decode(&value)
		if text, ok := value.(string); ok && err == nil {
			fields[name] = text
			continue
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			return fields
		}
		rest := strings.TrimLeft(soFar[start:], ": \t\r\n")
		if raw, ok := strings.CutPrefix(rest, `"`); ok {
			fields[name] = unquotePartial(raw)
		}
		return fields
	}
}

// unquotePartial decodes the beginning of a JSON string, up to an escape
// sequence that is not complete yet.
func unquotePartial(raw string) string {
	end := 0
	for end < len(raw) {
		size := 1
		if raw[end] == '\\' {
			size = 2
			if strings.HasPrefix(raw[end:], `\u`) {
				size = 6
				// The first half of a character outside the basic plane, such as an emoji.
				if len(raw) >= end+4 && strings.ContainsRune("dD", rune(raw[end+2])) && strings.ContainsRune("89abAB", rune(raw[end+3])) {
					size = 12
				}
			}
		}
		if end+size > len(raw) {
			break
		}
		end += size
	}
	var text string
	if json.Unmarshal([]byte(`"`+raw[:end]+`"`), &text) != nil {
		return ""
	}
	return strings.TrimRightFunc(text, func(r rune) bool { return r == unicode.ReplacementChar })
}
