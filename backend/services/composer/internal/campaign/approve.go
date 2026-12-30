package campaign

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

func blocked(message string) error {
	return &actionError{http.StatusConflict, "approval_blocked", message}
}

// audienceGrew refuses an approval that would send more messages on a channel
// than the marketer was shown. It returns nil if there are not more.
func audienceGrew(shown, now audience.Recipients) error {
	var changes []string
	for _, channel := range []struct {
		name       string
		shown, now int
	}{{"SMS", shown.SMS, now.SMS}, {"Email", shown.Email, now.Email}} {
		if channel.now > channel.shown {
			changes = append(changes, fmt.Sprintf("%s: %d messages instead of %d.", channel.name, channel.now, channel.shown))
		}
	}
	if changes == nil {
		return nil
	}
	return &actionError{http.StatusConflict, "audience_grew",
		"The audience has grown since you last saw it. " + strings.Join(changes, " ") + " Nothing was sent. Check the new numbers and approve again."}
}

// approve locks the campaign and starts the sending. An approved campaign is
// returned as it is, so that a second click sends nothing again.
func (a actions) approve(ctx context.Context, id, version int64) (*Campaign, error) {
	for {
		c, err := a.tryApprove(ctx, id, version)
		var server *pgconn.PgError
		if errors.As(err, &server) && server.Code == "40001" && ctx.Err() == nil {
			continue // the campaign changed after the snapshot was taken
		}
		return c, err
	}
}

// tryApprove does everything in one transaction with one snapshot, so the
// checks, the counts and the messages are about the same people and consents.
func (a actions) tryApprove(ctx context.Context, id, version int64) (c *Campaign, err error) {
	var refused error
	err = pgx.BeginTxFunc(ctx, a.store.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if c, err = load(ctx, tx, id, "FOR UPDATE"); err != nil || c.ApprovedAt != nil {
			return err
		}
		if err := c.editable(version); err != nil {
			return err
		}
		draft := c.CurrentDraft()
		if draft == nil {
			return blocked("There is no draft to approve.")
		}
		texts := draft.Content.Texts
		if err := checkVariables(texts); err != nil {
			return err
		}
		if strings.ContainsAny(texts.EmailSubject, drafting.LineBreaks) {
			return blocked("The email subject has a line break. Remove it.")
		}

		brief := c.currentBrief()
		segment, err := audience.Count(ctx, tx, brief.Segment.Rule)
		if err != nil {
			return err
		}
		people, err := audience.ListContacts(ctx, tx, brief.Segment.Rule)
		if err != nil {
			return err
		}
		checks := compare(texts, people, brief.brief.Tokens)
		// First, because the new counts are saved below: with another reason, the
		// marketer would not learn about them.
		grew := audienceGrew(brief.Segment.Recipients, segment.Recipients)
		if refused = grew; refused == nil {
			refused = checkPeople(texts, people, checks)
		}
		if refused != nil && grew == nil && reflect.DeepEqual(checks, draft.Checks) {
			return refused
		}

		// Also saved after a refusal, so that the marketer sees the new counts and
		// who is over a limit now. The next approval is compared with these counts.
		brief.Segment, draft.Checks = &segment, checks
		c.Version++
		if refused == nil {
			now, err := databaseTime(ctx, tx)
			if err != nil {
				return err
			}
			c.ApprovedAt = &now
			if _, err := outbox.AddAll(ctx, tx, events.MessageApprovedKey, messages(c.ID, texts, people)); err != nil {
				return err
			}
		}
		return save(ctx, tx, c, brief, draft) // often the same turn
	})
	if err == nil {
		err = refused
	}
	return c, err
}

type namedText struct {
	name, text string
	agreed     func(audience.Contact) bool
}

func named(t drafting.Texts) []namedText {
	return []namedText{
		{"SMS", t.SMS, agreedToSMS},
		{"email subject", t.EmailSubject, agreedToEmail},
		{"email body", t.EmailBody, agreedToEmail},
	}
}

// checkVariables refuses empty texts and every {{...}} that would reach people as it is.
func checkVariables(texts drafting.Texts) error {
	for _, field := range named(texts) {
		if strings.TrimSpace(field.text) == "" {
			return blocked("The " + field.name + " is empty.")
		}
		for _, match := range masking.Placeholder.FindAllStringSubmatch(field.text, -1) {
			if !slices.Contains(masking.Variables, match[1]) {
				return blocked("The " + field.name + " has an unknown variable: " + match[0])
			}
		}
	}
	return nil
}

// checkPeople refuses texts that do not work for everyone who would get them.
func checkPeople(texts drafting.Texts, people []audience.Contact, checks *Checks) error {
	if len(people) == 0 {
		return blocked("Nobody in this audience agreed to get messages.")
	}
	for _, over := range []struct {
		name  string
		limit int
		count int
	}{
		{"SMS", drafting.SMSLimit, len(checks.SMS.OverLimit)},
		{"email subject", drafting.EmailSubjectLimit, len(checks.EmailSubject.OverLimit)},
	} {
		if over.count > 0 {
			return blocked(fmt.Sprintf("The %s is over %d characters for %d of the recipients. Shorten it.", over.name, over.limit, over.count))
		}
	}
	for _, field := range named(texts) {
		empty := func(person audience.Recipient) bool {
			return strings.TrimSpace(Personalize(field.text, person)) == ""
		}
		// Only a text without words of its own can be empty for someone.
		if empty(audience.Recipient{}) && slices.ContainsFunc(people, func(c audience.Contact) bool { return field.agreed(c) && empty(c.Recipient) }) {
			return blocked("The " + field.name + " is empty for someone whose name or city is missing.")
		}
	}
	return nil
}

// messages yields one event per person and channel.
func messages(campaignID int64, texts drafting.Texts, people []audience.Contact) iter.Seq[events.MessageApproved] {
	return func(yield func(events.MessageApproved) bool) {
		for _, person := range people {
			message := events.MessageApproved{CampaignID: campaignID, UserID: person.UserID}
			if person.SMSConsent {
				message.Channel, message.Recipient = events.ChannelSMS, person.Phone
				message.Body = Personalize(texts.SMS, person.Recipient)
				if !yield(message) {
					return
				}
			}
			if person.EmailConsent {
				message.Channel, message.Recipient = events.ChannelEmail, person.Email
				message.Subject = Personalize(texts.EmailSubject, person.Recipient)
				message.Body = Personalize(texts.EmailBody, person.Recipient)
				if !yield(message) {
					return
				}
			}
		}
	}
}
