package campaign

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// Checks is what the marketer has to know about a draft.
type Checks struct {
	SMS           LengthCheck    `json:"sms"`
	EmailSubject  LengthCheck    `json:"email_subject"`
	ChangedValues []ChangedValue `json:"changed_values"`
}

// LengthCheck is about the length of a text after personalization.
type LengthCheck struct {
	// Longest gets the longest text. Nil if nobody gets it.
	Longest *audience.Recipient `json:"longest"`
	// OverLimit lists everyone whose text is too long and who agreed to the channel.
	OverLimit []audience.Recipient `json:"over_limit"`
}

// ChangedValue is a difference between the brief and a message. It is only a warning.
type ChangedValue struct {
	Channel    string  `json:"channel"`
	BriefValue *string `json:"brief_value"` // nil if only the message has a value
	TextValue  *string `json:"text_value"`  // nil if the message lost the value
}

// check compares texts with the people who would get them now and with the brief.
func check(ctx context.Context, db *pgxpool.Pool, rule audience.Rule, brief []masking.Token, texts drafting.Texts) (*Checks, error) {
	bySMS, err := audience.ListRecipients(ctx, db, rule, events.ChannelSMS)
	if err != nil {
		return nil, err
	}
	byEmail, err := audience.ListRecipients(ctx, db, rule, events.ChannelEmail)
	if err != nil {
		return nil, err
	}
	return &Checks{
		SMS:          checkLength(texts.SMS, bySMS, drafting.SMSLimit),
		EmailSubject: checkLength(texts.EmailSubject, byEmail, drafting.EmailSubjectLimit),
		ChangedValues: append(
			changedValues(events.ChannelSMS, texts.SMS, texts.SMS, brief),
			changedValues(events.ChannelEmail, texts.EmailBody, texts.EmailSubject+"\n"+texts.EmailBody, brief)...),
	}, nil
}

func checkLength(text string, people []audience.Recipient, limit int) LengthCheck {
	result := LengthCheck{OverLimit: []audience.Recipient{}}
	longest := -1
	for _, person := range people {
		length := utf8.RuneCountInString(Personalize(text, person))
		if length > longest {
			longest, result.Longest = length, &person
		}
		if length > limit {
			result.OverLimit = append(result.OverLimit, person)
		}
	}
	return result
}

// Personalize fills in the variables for a person. Unknown ones stay as they are.
func Personalize(text string, person audience.Recipient) string {
	return masking.Placeholder.ReplaceAllStringFunc(text, func(placeholder string) string {
		switch placeholder {
		case "{{first_name}}":
			return person.FirstName
		case "{{last_name}}":
			return person.LastName
		case "{{city}}":
			return person.City
		}
		return placeholder
	})
}

// changedValues finds offers of the brief that main lost, and values anywhere in
// the text that the brief does not have. One of each of the same kind is a change.
func changedValues(channel, main, text string, brief []masking.Token) []ChangedValue {
	inMain := masking.Find(main)
	var added []masking.Token
	for _, value := range masking.Find(text) {
		if !contains(brief, value) && !contains(added, value) {
			added = append(added, value)
		}
	}

	changes := []ChangedValue{}
	var lost []masking.Token
	for _, offer := range brief {
		needed := offer.Role == masking.RoleOffer && (channel == events.ChannelEmail || drafting.InBothMessages(offer.Kind))
		if !needed || contains(inMain, offer) || contains(lost, offer) {
			continue
		}
		lost = append(lost, offer)
		change := ChangedValue{Channel: channel, BriefValue: &offer.Value}
		if i := slices.IndexFunc(added, func(t masking.Token) bool { return t.Kind == offer.Kind }); i >= 0 {
			change.TextValue = &added[i].Value
			added = slices.Delete(slices.Clone(added), i, i+1)
		}
		changes = append(changes, change)
	}
	for _, value := range added {
		changes = append(changes, ChangedValue{Channel: channel, TextValue: &value.Value})
	}
	return changes
}

func contains(list []masking.Token, value masking.Token) bool {
	return slices.ContainsFunc(list, func(t masking.Token) bool { return masking.Equal(t, value) })
}
