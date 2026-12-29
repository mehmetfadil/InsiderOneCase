// Package audience owns the users, their shopping history and their consents.
package audience

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/outbox"
)

var (
	// ErrNotFound means that there is no such user.
	ErrNotFound = errors.New("user not found")
	// ErrPhoneTaken means that another user has the phone number.
	ErrPhoneTaken = errors.New("the phone number belongs to another user")
	// ErrInvalidPhone means that the phone number is not in the stored form.
	ErrInvalidPhone = errors.New("the phone number must be +90 followed by 10 digits")
)

// phoneFormat is also a constraint in the database. Checking it here first keeps
// invalid rows out of the PostgreSQL log, which would show all their values.
var phoneFormat = regexp.MustCompile(`^\+90[0-9]{10}$`)

// User is a new user with the full history to store.
type User struct {
	FirstName, LastName string
	Email               string // identifies the user, ignoring case
	Phone               string // +90 and 10 digits, unique
	City                string
	SMSConsent          bool
	EmailConsent        bool
	CartAdditions       []time.Time
	Purchases           []Purchase
}

// Purchase is one completed order.
type Purchase struct {
	AmountMinor int64 // in the smallest currency unit, greater than 0
	At          time.Time
}

// StoreUser stores a user and the events for their consents in one transaction.
// If a user with the same email exists, it changes nothing and returns false.
// It fails with ErrPhoneTaken or ErrInvalidPhone if the phone cannot be stored.
func StoreUser(ctx context.Context, db *pgxpool.Pool, u User) (created bool, err error) {
	if !phoneFormat.MatchString(u.Phone) {
		return false, ErrInvalidPhone
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO users (first_name, last_name, email, phone, city)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT DO NOTHING
			RETURNING id`, u.FirstName, u.LastName, u.Email, u.Phone, u.City).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			// The email or the phone exists. Only a new email is an error.
			var emailExists bool
			err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT FROM users WHERE lower(email) = lower($1))`, u.Email).Scan(&emailExists)
			if err == nil && !emailExists {
				return ErrPhoneTaken
			}
			return err
		}
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO cart_additions (user_id, added_at)
			SELECT $1::bigint, unnest($2::timestamptz[])`, id, u.CartAdditions); err != nil {
			return err
		}
		amounts, times := make([]int64, len(u.Purchases)), make([]time.Time, len(u.Purchases))
		for i, p := range u.Purchases {
			amounts[i], times[i] = p.AmountMinor, p.At
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchases (user_id, amount_minor, purchased_at)
			SELECT $1::bigint, * FROM unnest($2::bigint[], $3::timestamptz[])`, id, amounts, times); err != nil {
			return err
		}

		for channel, granted := range map[string]bool{
			events.ChannelSMS:   u.SMSConsent,
			events.ChannelEmail: u.EmailConsent,
		} {
			consent := events.ConsentChanged{UserID: id, Channel: channel, Granted: &granted, Version: 1}
			if _, err := tx.Exec(ctx, `
				INSERT INTO consents (user_id, channel, granted, version) VALUES ($1, $2, $3, $4)`,
				consent.UserID, consent.Channel, consent.Granted, consent.Version); err != nil {
				return err
			}
			if err := outbox.Add(ctx, tx, events.ConsentChangedKey, consent); err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return created && err == nil, err
}

// SetConsent changes a consent and saves its event in one transaction, and
// returns the current state. Setting the value it already has does nothing.
func SetConsent(ctx context.Context, db *pgxpool.Pool, userID int64, channel string, granted bool) (events.ConsentChanged, error) {
	consent := events.ConsentChanged{UserID: userID, Channel: channel, Granted: &granted}
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// The row lock makes concurrent changes wait for each other.
		var current bool
		err := tx.QueryRow(ctx, `
			SELECT granted, version FROM consents
			WHERE user_id = $1 AND channel = $2
			FOR UPDATE`, userID, channel).Scan(&current, &consent.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || current == granted {
			return err
		}

		consent.Version++
		if _, err := tx.Exec(ctx, `
			UPDATE consents SET granted = $3, version = $4
			WHERE user_id = $1 AND channel = $2`, userID, channel, granted, consent.Version); err != nil {
			return err
		}
		return outbox.Add(ctx, tx, events.ConsentChangedKey, consent)
	})
	return consent, err
}
