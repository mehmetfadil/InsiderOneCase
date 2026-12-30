package campaign

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
)

var goodTexts = drafting.Texts{SMS: "Hi {{first_name}} {{last_name}} from {{city}}: 20%", EmailSubject: "20% for {{first_name}}", EmailBody: "Dear {{first_name}}, 20% off"}

// draft creates a campaign with these texts, ready to be approved. It is for
// Al (SMS and email) and Abdurrahmangazi (SMS) in Ankara.
func (f fixture) draft(texts drafting.Texts) *Campaign {
	f.t.Helper()
	f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)
	return f.must(f.saveContent(ctx, c.ID, c.Version, texts))
}

// approvedMessages reads the events for delivery the way delivery does.
func (f fixture) approvedMessages() map[string]events.MessageApproved {
	f.t.Helper()
	rows, err := f.store.db.Query(ctx, `SELECT payload FROM outbox WHERE routing_key = 'message.approved'`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	result := map[string]events.MessageApproved{}
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			f.t.Fatal(err)
		}
		e, err := events.ParseMessageApproved(payload)
		if err != nil {
			f.t.Fatalf("delivery would reject an event: %v", err)
		}
		key := fmt.Sprint(e.Channel, " ", e.UserID)
		if _, exists := result[key]; exists {
			f.t.Errorf("two events for %s", key)
		}
		result[key] = e
	}
	if rows.Err() != nil {
		f.t.Fatal(rows.Err())
	}
	return result
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.store.db.Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func TestApprove(t *testing.T) {
	f := setup(t, nil)
	draft := f.draft(goodTexts)
	c := f.must(f.approve(ctx, draft.ID, draft.Version))
	if c.Status != Approved || c.ApprovedAt == nil || c.Version != draft.Version+1 {
		t.Errorf("got %+v", c)
	}
	if got := c.Summary().Recipients; *got != (audience.Recipients{SMS: 2, Email: 1}) {
		t.Errorf("targeted: %+v", got)
	}
	want := map[string]events.MessageApproved{
		"sms 1":   {CampaignID: c.ID, UserID: 1, Channel: "sms", Recipient: "+900000000000", Body: "Hi Al Test from Ankara: 20%"},
		"email 1": {CampaignID: c.ID, UserID: 1, Channel: "email", Recipient: "p0@example.com", Subject: "20% for Al", Body: "Dear Al, 20% off"},
		"sms 2":   {CampaignID: c.ID, UserID: 2, Channel: "sms", Recipient: "+900000000001", Body: "Hi Abdurrahmangazi Test from Ankara: 20%"},
	}
	got := f.approvedMessages()
	if len(got) != len(want) {
		t.Errorf("got %d messages: %+v", len(got), got)
	}
	for key, message := range want {
		if got[key] != message {
			t.Errorf("%s: got %+v, want %+v", key, got[key], message)
		}
	}

	// Again, with the old version, as after a double click.
	again := f.must(f.approve(ctx, draft.ID, draft.Version))
	if again.Version != c.Version || !again.ApprovedAt.Equal(*c.ApprovedAt) || len(f.approvedMessages()) != 3 {
		t.Errorf("the second approval changed something: %+v", again)
	}
	for name, action := range map[string]func() (*Campaign, error){
		"message":    func() (*Campaign, error) { return f.sendMessage(ctx, c.ID, c.Version, "Shorter") },
		"regenerate": func() (*Campaign, error) { return f.regenerate(ctx, c.ID, c.Version, testBrief) },
		"content":    func() (*Campaign, error) { return f.saveContent(ctx, c.ID, c.Version, goodTexts) },
		"cancel":     func() (*Campaign, error) { return f.cancel(ctx, c.ID, c.Version) },
		"retry":      func() (*Campaign, error) { return f.retry(ctx, c.ID) },
	} {
		if _, err := action(); !errors.Is(err, errLocked) {
			t.Errorf("%s after the approval: %v", name, err)
		}
	}
}

// notApproved checks that the refused approval left nothing behind.
func (f fixture) notApproved(id int64) *Campaign {
	f.t.Helper()
	c := f.must(f.store.get(ctx, id))
	if c.ApprovedAt != nil || c.Status == Approved || len(f.approvedMessages()) != 0 {
		f.t.Errorf("approved: %+v", c)
	}
	return c
}

func TestApprovalIsBlockedByTheTexts(t *testing.T) {
	f := setup(t, nil)
	f.exec(`UPDATE users SET last_name = '' WHERE id = 1`)
	c := f.draft(goodTexts)
	for name, texts := range map[string]drafting.Texts{
		"empty SMS":         {SMS: " \n", EmailSubject: "b", EmailBody: "c"},
		"empty subject":     {SMS: "a", EmailSubject: "", EmailBody: "c"},
		"empty body":        {SMS: "a", EmailSubject: "b", EmailBody: ""},
		"empty for someone": {SMS: "a", EmailSubject: "{{last_name}}", EmailBody: "c"},
		"unknown in SMS":    {SMS: "Hi {{name}}", EmailSubject: "b", EmailBody: "c"},
		"unknown in body":   {SMS: "a", EmailSubject: "b", EmailBody: "{{ first_name }}"},
		// Al fits exactly, Abdurrahmangazi does not.
		"SMS too long": {SMS: "{{first_name}}" + strings.Repeat("ş", 158), EmailSubject: "b", EmailBody: "c"},
		// Only Al gets the email.
		"subject too long": {SMS: "a", EmailSubject: "{{first_name}}" + strings.Repeat("ş", 79), EmailBody: "c"},
	} {
		c = f.must(f.saveContent(ctx, c.ID, c.Version, texts))
		_, err := f.approve(ctx, c.ID, c.Version)
		f.refused("approval_blocked", err)
		if after := f.notApproved(c.ID); after.Version != c.Version {
			t.Errorf("%s: the version changed, although the checks are the same", name)
		}
	}

	// Exactly at the limits. Nobody else in the audience gets the email.
	c = f.must(f.saveContent(ctx, c.ID, c.Version, drafting.Texts{
		SMS: "{{first_name}}" + strings.Repeat("ş", 160-len("Abdurrahmangazi")), EmailSubject: "{{first_name}}" + strings.Repeat("ş", 78), EmailBody: "c"}))
	f.must(f.approve(ctx, c.ID, c.Version))
}

func (f fixture) setConsent(userID int64, channel string, granted bool) {
	f.t.Helper()
	if _, err := audience.SetConsent(ctx, f.store.db, userID, channel, granted); err != nil {
		f.t.Fatal(err)
	}
}

// More messages than the marketer was shown need another approval.
func TestApprovalAsksAgainWhenTheAudienceGrew(t *testing.T) {
	f := setup(t, nil)
	c := f.draft(goodTexts) // for 2 SMS and 1 email
	f.setConsent(2, events.ChannelEmail, true)
	f.setConsent(1, events.ChannelSMS, false) // fewer SMS do not make up for it
	_, err := f.approve(ctx, c.ID, c.Version)
	f.refused("audience_grew", err)
	if message := fmt.Sprint(err); !strings.Contains(message, "Email: 2 messages instead of 1.") || strings.Contains(message, "SMS") {
		t.Errorf("message: %s", message)
	}
	refreshed := f.notApproved(c.ID)
	if got := *refreshed.Summary().Recipients; got != (audience.Recipients{SMS: 1, Email: 2}) || refreshed.Version != c.Version+1 {
		t.Errorf("shown now: %+v, version %d", got, refreshed.Version)
	}
	// The second click of a double click has not seen the new numbers.
	_, err = f.approve(ctx, c.ID, c.Version)
	f.refused("stale_version", err)

	// It grew again.
	f.setConsent(1, events.ChannelSMS, true)
	_, err = f.approve(ctx, c.ID, refreshed.Version)
	f.refused("audience_grew", err)
	refreshed = f.notApproved(c.ID)

	c = f.must(f.approve(ctx, c.ID, refreshed.Version))
	if c.Status != Approved || len(f.approvedMessages()) != 4 {
		t.Errorf("status %s, messages: %+v", c.Status, f.approvedMessages())
	}
}

// The draft was fine when it was saved, but the people changed since then.
func TestApprovalChecksTheCurrentPeople(t *testing.T) {
	f := setup(t, nil)
	long := drafting.Texts{SMS: "{{first_name}}" + strings.Repeat("a", 145), EmailSubject: "b", EmailBody: "c"}
	c := f.draft(long)
	f.setConsent(3, events.ChannelSMS, true) // Muhammedabdullah
	// The growth comes first, or the marketer would not learn about it. The same
	// answer also has who is over the limit.
	_, err := f.approve(ctx, c.ID, c.Version)
	f.refused("audience_grew", err)
	refreshed := f.notApproved(c.ID)
	if over := refreshed.CurrentDraft().Checks.SMS.OverLimit; len(over) != 1 || over[0].FirstName != "Muhammedabdullah" || refreshed.Version != c.Version+1 {
		t.Errorf("over the limit: %+v, version %d", over, refreshed.Version)
	}
	_, err = f.approve(ctx, c.ID, refreshed.Version)
	f.refused("approval_blocked", err)

	// The same number of messages, but for other people.
	f.setConsent(3, events.ChannelSMS, false)
	c = f.must(f.saveContent(ctx, c.ID, refreshed.Version, long))
	f.setConsent(3, events.ChannelSMS, true)
	_, err = f.approve(ctx, c.ID, c.Version)
	f.refused("approval_blocked", err)
	refreshed = f.notApproved(c.ID)
	if over := refreshed.CurrentDraft().Checks.SMS.OverLimit; len(over) != 1 || refreshed.Version != c.Version+1 {
		t.Errorf("over the limit: %+v, version %d", over, refreshed.Version)
	}

	// Fewer messages need no second approval.
	c = f.must(f.saveContent(ctx, c.ID, refreshed.Version, goodTexts))
	f.setConsent(1, events.ChannelEmail, false)
	c = f.must(f.approve(ctx, c.ID, c.Version))
	if got := *c.Summary().Recipients; got != (audience.Recipients{SMS: 3, Email: 0}) || len(f.approvedMessages()) != 3 {
		t.Errorf("targeted: %+v, messages: %+v", got, f.approvedMessages())
	}
}

func TestSubjectIsASingleLine(t *testing.T) {
	f := setup(t, nil)
	c := f.draft(goodTexts)
	for _, lineBreak := range []string{"\n", "\r", "\r\n", "\v", "\f", "\u0085", "\u2028", "\u2029"} {
		_, err := f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "a\nb", EmailSubject: "a" + lineBreak + "Bcc: b", EmailBody: "c"})
		f.refused("invalid_request", err)
		// Saved before this was checked.
		f.exec(`UPDATE turns SET content = jsonb_set(content::jsonb, '{email_subject}', to_jsonb($2::text)) WHERE campaign_id = $1`, c.ID, "a"+lineBreak+"b")
		_, err = f.approve(ctx, c.ID, c.Version)
		f.refused("approval_blocked", err)
		f.notApproved(c.ID)
	}
	c = f.must(f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "a\nb", EmailSubject: "b", EmailBody: "c\nd"}))
	f.must(f.approve(ctx, c.ID, c.Version))
}

func TestApprovalNeedsRecipients(t *testing.T) {
	f := setup(t, nil)
	c := f.draft(drafting.Texts{SMS: "a", EmailSubject: "b"})
	f.exec(`UPDATE consents SET granted = false WHERE channel = 'email'`)
	_, err := f.approve(ctx, c.ID, c.Version)
	f.refused("approval_blocked", err) // the empty body, although nobody would get it
	f.notApproved(c.ID)

	c = f.must(f.saveContent(ctx, c.ID, c.Version, goodTexts))
	f.exec(`UPDATE consents SET granted = false`)
	_, err = f.approve(ctx, c.ID, c.Version)
	f.refused("approval_blocked", err)
	f.notApproved(c.ID)
}

func TestApprovalNeedsACurrentDraft(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		switch call {
		case 3: // the follow-up
			close(started)
			<-release // and then answers, although it was cancelled
		case 4: // the second brief
			return &llm.Error{Failure: llm.Refused, Reason: "no"}
		}
		return nil
	})
	c := f.draft(goodTexts)
	_, err := f.approve(ctx, c.ID, c.Version-1)
	f.refused("stale_version", err)
	_, err = f.approve(ctx, 99, 1)
	if !errors.Is(err, errNotFound) {
		t.Errorf("unknown campaign: %v", err)
	}

	c = f.must(f.sendMessage(ctx, c.ID, c.Version, "Make it 30%"))
	<-started
	_, err = f.approve(ctx, c.ID, c.Version)
	f.refused("stale_version", err)
	f.notApproved(c.ID)

	c = f.must(f.cancel(ctx, c.ID, c.Version))
	c = f.must(f.regenerate(ctx, c.ID, c.Version, "Remind people in Bursa."))
	c = f.settled(c.ID)
	_, err = f.approve(ctx, c.ID, c.Version)
	f.refused("approval_blocked", err) // the draft before belongs to another brief
	f.notApproved(c.ID)
	close(release)
}

// A late answer to a cancelled follow-up must not change an approved campaign.
func TestLateAnswerAfterTheApproval(t *testing.T) {
	f := setup(t, nil)
	stop := f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)
	stop()
	c = f.must(f.sendMessage(ctx, c.ID, c.Version, "Make it 30%"))
	held, err := f.store.claim(ctx, time.Hour, 5)
	if err != nil || held == nil {
		t.Fatalf("no turn to work on: %v", err)
	}
	c = f.must(f.cancel(ctx, c.ID, c.Version))
	c = f.must(f.approve(ctx, c.ID, c.Version))

	w := NewWorker(f.store.db, f.model, fast)
	if err := w.ready(ctx, held, held.last(), goodTexts, nil); !errors.Is(err, errLeaseLost) {
		t.Errorf("the late answer was saved: %v", err)
	}
	if err := f.store.savePartial(ctx, c.ID, held.last(), Content{Texts: goodTexts}); !errors.Is(err, errLeaseLost) {
		t.Errorf("late text was streamed: %v", err)
	}
	if after := f.must(f.store.get(ctx, c.ID)); after.Version != c.Version || after.Status != Approved {
		t.Errorf("the campaign changed: %+v", after)
	}
}

// The counts and the messages come from the moment the approval started, although
// a consent changes in the middle of it. That change reaches delivery as its own event.
func TestApprovalUsesOneSnapshot(t *testing.T) {
	f := setup(t, nil)
	c := f.draft(goodTexts)
	change, err := f.store.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(ctx)
	if _, err := change.Exec(ctx, `LOCK TABLE consents`); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err = f.approve(ctx, c.ID, c.Version)
	}()
	testenv.Eventually(t, "the approval waits for the consents", func() bool {
		return testenv.Count(t, f.store.db, `
			SELECT count(*) FROM pg_locks
			WHERE database = (SELECT oid FROM pg_database WHERE datname = current_database()) AND relation = 'consents'::regclass AND NOT granted`) > 0
	})
	if _, err := change.Exec(ctx, `UPDATE consents SET granted = false`); err != nil {
		t.Fatal(err)
	}
	if err := change.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	f.must(c, err)
	if got := *c.Summary().Recipients; got != (audience.Recipients{SMS: 2, Email: 1}) || len(f.approvedMessages()) != 3 {
		t.Errorf("targeted: %+v, messages: %+v", got, f.approvedMessages())
	}
}

// Replicas share nothing but the database, so this is the same as several clicks
// that reach different replicas.
func TestApprovalRaces(t *testing.T) {
	f := setup(t, nil)
	f.start(fast)
	for name, rival := range map[string]func(c *Campaign) error{
		"approval": func(c *Campaign) error { _, err := f.approve(ctx, c.ID, c.Version); return err },
		"edit": func(c *Campaign) error {
			_, err := f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "edited", EmailSubject: "edited", EmailBody: "edited"})
			return err
		},
		"follow-up": func(c *Campaign) error { _, err := f.sendMessage(ctx, c.ID, c.Version, "Make it 30%"); return err },
	} {
		for range 10 {
			c := f.settled(f.must(f.create(ctx, testBrief)).ID)
			c = f.must(f.saveContent(ctx, c.ID, c.Version, goodTexts))
			var group sync.WaitGroup
			var approveErr, rivalErr error
			group.Go(func() { _, approveErr = f.approve(ctx, c.ID, c.Version) })
			group.Go(func() { rivalErr = rival(c) })
			group.Wait()

			messages := testenv.Count(t, f.store.db, `SELECT count(*) FROM outbox WHERE payload->'campaign_id' = to_jsonb($1::bigint)`, c.ID)
			edited := testenv.Count(t, f.store.db, `SELECT count(*) FROM outbox WHERE payload->'campaign_id' = to_jsonb($1::bigint) AND payload->>'body' = 'edited'`, c.ID)
			switch {
			case name == "approval":
				if approveErr != nil || rivalErr != nil || messages != 3 {
					t.Fatalf("two approvals: %v, %v, %d messages", approveErr, rivalErr, messages)
				}
			case approveErr == nil:
				if !errors.Is(rivalErr, errLocked) || messages != 3 || edited != 0 {
					t.Fatalf("%s after the approval: %v, %d messages", name, rivalErr, messages)
				}
			default:
				if f.refused("stale_version", approveErr); rivalErr != nil || messages != 0 {
					t.Fatalf("%s before the approval: %v, %d messages", name, rivalErr, messages)
				}
			}
		}
	}
}
