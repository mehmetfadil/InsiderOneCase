package audience

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
)

// Rule says who gets a campaign. All conditions must be true.
type Rule struct {
	// Everyone is true only if the brief clearly says so. A rule without
	// conditions is otherwise invalid, so that it never means everyone by accident.
	Everyone   bool        `json:"everyone"`
	Conditions []Condition `json:"conditions"`
}

// Condition is one condition. Its type decides which other fields are set.
type Condition struct {
	Type   string   `json:"type"`
	Cities []string `json:"cities,omitempty"`
	Days   int      `json:"days,omitempty"`
	// Year means from 1 January of that year until now, instead of Days, which
	// then only say how many days that was when the brief was read.
	Year        int    `json:"year,omitempty"`
	Comparison  string `json:"comparison,omitempty"`
	Count       *int64 `json:"count,omitempty"`
	AmountMinor *int64 `json:"amount_minor,omitempty"` // in kuruş
}

// turkey has no daylight saving time.
var turkey = time.FixedZone("Europe/Istanbul", 3*60*60)

// CurrentYear is the calendar year in Turkey.
func CurrentYear(now time.Time) int { return now.In(turkey).Year() }

// SinceNewYear sets the period from 1 January of this year until now.
func (c *Condition) SinceNewYear(now time.Time) {
	c.Year, c.Days = CurrentYear(now), now.In(turkey).YearDay()
}

// The supported condition types.
const (
	City          = "city"
	AddedToCart   = "added_to_cart"
	Purchased     = "purchased"
	NotPurchased  = "not_purchased"
	PurchaseCount = "purchase_count"
	TotalSpend    = "total_spend"
)

// The supported comparisons.
const (
	MoreThan = "more_than" // without the value itself, unlike AtLeast
	AtLeast  = "at_least"
	LessThan = "less_than" // without the value itself, unlike AtMost
	AtMost   = "at_most"
	Exactly  = "exactly"
)

const (
	maxConditions = 20
	maxCities     = 100
	maxCityLength = 100
	maxDays       = 3650
)

var operators = map[string]string{MoreThan: ">", AtLeast: ">=", LessThan: "<", AtMost: "<=", Exactly: "="}

// Validate rejects a rule that is incomplete or would match everyone although
// it does not say so. The error does not repeat any value of the rule.
func (r Rule) Validate() error {
	if r.Everyone != (len(r.Conditions) == 0) {
		return errors.New("everyone and conditions contradict each other")
	}
	if len(r.Conditions) > maxConditions {
		return errors.New("too many conditions")
	}
	for i, c := range r.Conditions {
		if err := c.validate(); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	return nil
}

func (c Condition) validate() error {
	switch c.Type {
	case City:
		if len(c.Cities) == 0 || len(c.Cities) > maxCities {
			return errors.New("invalid number of cities")
		}
		for _, city := range c.Cities {
			if FoldCity(city) == "" || len(city) > maxCityLength {
				return errors.New("invalid city")
			}
		}
		return nil
	case AddedToCart, Purchased, NotPurchased:
		if c.Days < 1 || c.Days > maxDays {
			return errors.New("invalid number of days")
		}
		if c.Year != 0 && (c.Year < 2000 || c.Year > 2100) {
			return errors.New("invalid year")
		}
		return nil
	case PurchaseCount:
		return validateComparison(c.Comparison, c.Count)
	case TotalSpend:
		return validateComparison(c.Comparison, c.AmountMinor)
	}
	return errors.New("unknown type")
}

func validateComparison(comparison string, value *int64) error {
	switch {
	case operators[comparison] == "":
		return errors.New("unknown comparison")
	case value == nil || *value < 0:
		return errors.New("invalid value")
	case comparison == AtLeast && *value == 0:
		return errors.New("at least 0 matches everyone")
	case comparison == LessThan && *value == 0:
		return errors.New("less than 0 matches nobody")
	}
	return nil
}

// Segment is a rule with the people it matches.
type Segment struct {
	Rule
	Matched    int        `json:"matched"`
	Recipients Recipients `json:"recipients"`
}

// Recipients counts the matching people who agreed to each channel.
type Recipients struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

// Recipient is a person with the values of the personalization variables.
type Recipient struct {
	UserID    int64  `json:"user_id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	City      string `json:"city"`
}

// querier is the pool, or a transaction to read everything from one snapshot.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Count finds how many people a valid rule matches right now. Cities are
// returned in the spelling of the user data.
func Count(ctx context.Context, db querier, rule Rule) (Segment, error) {
	query, err := newQuery(ctx, db, &rule)
	if err != nil {
		return Segment{}, err
	}
	segment := Segment{Rule: rule}
	err = db.QueryRow(ctx, `
		SELECT count(*),
			count(*) FILTER (WHERE `+consented(events.ChannelSMS)+`),
			count(*) FILTER (WHERE `+consented(events.ChannelEmail)+`)
		FROM users u WHERE `+query.where, query.args...).
		Scan(&segment.Matched, &segment.Recipients.SMS, &segment.Recipients.Email)
	return segment, err
}

// Contact is a recipient with everything that is needed to send to them.
type Contact struct {
	Recipient
	Phone, Email             string
	SMSConsent, EmailConsent bool // at least one is true
}

// ListContacts returns the people a valid rule matches right now who agreed to
// at least one channel.
func ListContacts(ctx context.Context, db querier, rule Rule) ([]Contact, error) {
	query, err := newQuery(ctx, db, &rule)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT * FROM (
			SELECT u.id, u.first_name, u.last_name, u.city, u.phone, u.email,
				`+consented(events.ChannelSMS)+` AS sms, `+consented(events.ChannelEmail)+` AS email_consent
			FROM users u WHERE `+query.where+`
		) matched WHERE sms OR email_consent ORDER BY id`, query.args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Contact, err error) {
		err = row.Scan(&c.UserID, &c.FirstName, &c.LastName, &c.City, &c.Phone, &c.Email, &c.SMSConsent, &c.EmailConsent)
		return c, err
	})
}

// consented takes one of the channel constants, never outside input.
func consented(channel string) string {
	return `EXISTS (SELECT FROM consents c WHERE c.user_id = u.id AND c.channel = '` + channel + `' AND c.granted)`
}

// query is a condition on "users u". Every value of the rule is a parameter.
type query struct {
	where string
	args  []any
}

func newQuery(ctx context.Context, db querier, rule *Rule) (query, error) {
	if err := rule.Validate(); err != nil {
		return query{}, err
	}
	if rule.Everyone {
		return query{where: "true"}, nil
	}

	var q query
	var parts []string
	param := func(value any) string {
		q.args = append(q.args, value)
		return fmt.Sprintf("$%d", len(q.args))
	}
	// The first moment of the period.
	since := func(c Condition) string {
		if c.Year != 0 {
			return param(time.Date(c.Year, time.January, 1, 0, 0, 0, 0, turkey)) + `::timestamptz`
		}
		return `now() - make_interval(days => ` + param(c.Days) + `)`
	}
	conditions := slices.Clone(rule.Conditions)
	for i, c := range conditions {
		switch c.Type {
		case City:
			spellings, names, err := matchCities(ctx, db, c.Cities)
			if err != nil {
				return query{}, err
			}
			conditions[i].Cities = names
			parts = append(parts, `u.city = ANY(`+param(spellings)+`::text[])`)
		case AddedToCart:
			parts = append(parts, `EXISTS (SELECT FROM cart_additions a
				WHERE a.user_id = u.id AND a.added_at >= `+since(c)+`)`)
		case Purchased, NotPurchased:
			exists := `EXISTS (SELECT FROM purchases p
				WHERE p.user_id = u.id AND p.purchased_at >= ` + since(c) + `)`
			if c.Type == NotPurchased {
				exists = "NOT " + exists
			}
			parts = append(parts, exists)
		case PurchaseCount:
			parts = append(parts, `(SELECT count(*) FROM purchases p WHERE p.user_id = u.id) `+
				operators[c.Comparison]+` `+param(*c.Count)+`::bigint`)
		case TotalSpend:
			parts = append(parts, `(SELECT coalesce(sum(p.amount_minor), 0) FROM purchases p WHERE p.user_id = u.id) `+
				operators[c.Comparison]+` `+param(*c.AmountMinor)+`::bigint`)
		default:
			return query{}, errors.New("unknown condition type")
		}
	}
	rule.Conditions = conditions
	q.where = strings.Join(parts, "\n AND ")
	return q, nil
}

// matchCities finds every spelling the user data has for the cities, and one
// name per city to show. A city where no user lives keeps its name.
func matchCities(ctx context.Context, db querier, cities []string) (spellings, names []string, err error) {
	rows, err := db.Query(ctx, `SELECT city FROM users GROUP BY city ORDER BY count(*) DESC, city`)
	if err != nil {
		return nil, nil, err
	}
	stored, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, nil, err
	}
	spellings = []string{}
	seen := map[string]bool{}
	for _, city := range cities {
		key := FoldCity(city)
		if seen[key] {
			continue
		}
		seen[key] = true
		name := strings.TrimSpace(city)
		found := false
		for _, s := range stored {
			if FoldCity(s) == key {
				if !found {
					name, found = s, true
				}
				spellings = append(spellings, s)
			}
		}
		names = append(names, name)
	}
	return spellings, names, nil
}

// FoldCity gives every spelling of a city the same form, whatever the case and
// the accents: İstanbul, Istanbul and ISTANBUL.
func FoldCity(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Mn, r): // the accent of a decomposed letter
			return -1
		case r == 'ı':
			return 'i'
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(strings.TrimSpace(name)))
}
