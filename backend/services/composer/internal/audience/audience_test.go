package audience

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

func exampleUser() User {
	now := time.Now()
	return User{
		FirstName: "Ada", LastName: "Example", Email: "ada@example.com", Phone: "+900000000000", City: "Izmir",
		SMSConsent:    true,
		CartAdditions: []time.Time{now, now.AddDate(0, 0, -3)},
		Purchases:     []Purchase{{AmountMinor: 12050, At: now}},
	}
}

// storeExample stores the example user and returns the ID.
func storeExample(t *testing.T, db *pgxpool.Pool) int64 {
	t.Helper()
	if created, err := StoreUser(context.Background(), db, exampleUser()); err != nil || !created {
		t.Fatalf("StoreUser = %v, %v, want true", created, err)
	}
	return int64(testenv.Count(t, db, `SELECT id FROM users`))
}

func TestStoreUser(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	storeExample(t, db)

	for sql, want := range map[string]int{
		`SELECT count(*) FROM cart_additions`:                                                        2,
		`SELECT sum(amount_minor) FROM purchases`:                                                    12050,
		`SELECT count(*) FROM consents WHERE version = 1 AND granted = (channel = 'sms')`:            2,
		`SELECT count(*) FROM outbox o JOIN consents c ON o.payload = to_jsonb(c)`:                   2,
		`SELECT count(*) FROM outbox WHERE routing_key = 'consent.changed' AND published_at IS NULL`: 2,
	} {
		if got := testenv.Count(t, db, sql); got != want {
			t.Errorf("%s = %d, want %d", sql, got, want)
		}
	}
}

func TestStoreUserWithoutHistory(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	user := exampleUser()
	user.CartAdditions, user.Purchases = nil, nil
	if created, err := StoreUser(context.Background(), db, user); err != nil || !created {
		t.Fatalf("StoreUser = %v, %v, want true", created, err)
	}
}

func TestStoreUserDoesNotChangeAnExistingUser(t *testing.T) {
	ctx := context.Background()
	db := testenv.Database(t, migrations.FS)
	id := storeExample(t, db)
	if _, err := SetConsent(ctx, db, id, events.ChannelSMS, false); err != nil {
		t.Fatal(err)
	}
	const state = `
		SELECT concat((SELECT json_agg(u) FROM users u), (SELECT json_agg(c ORDER BY channel) FROM consents c),
			(SELECT count(*) FROM cart_additions), (SELECT count(*) FROM purchases), (SELECT count(*) FROM outbox))`
	var before, after string
	if err := db.QueryRow(ctx, state).Scan(&before); err != nil {
		t.Fatal(err)
	}

	again := exampleUser()
	again.Email, again.City = "ADA@example.com", "Ankara"
	if created, err := StoreUser(ctx, db, again); err != nil || created {
		t.Fatalf("StoreUser = %v, %v, want false", created, err)
	}
	if err := db.QueryRow(ctx, state).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("state changed from %s to %s", before, after)
	}
}

func TestStoreUserSavesNothingOnFailure(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	user := exampleUser()
	user.Purchases = append(user.Purchases, Purchase{AmountMinor: -1, At: time.Now()})
	if created, err := StoreUser(context.Background(), db, user); err == nil || created {
		t.Fatalf("StoreUser = %v, %v, want an error", created, err)
	}
	if n := rows(t, db); n != 0 {
		t.Errorf("%d rows left behind", n)
	}
}

// rows counts everything that StoreUser writes.
func rows(t *testing.T, db *pgxpool.Pool) int {
	t.Helper()
	return testenv.Count(t, db, `
		SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM consents) + (SELECT count(*) FROM cart_additions)
			+ (SELECT count(*) FROM purchases) + (SELECT count(*) FROM outbox)`)
}

func TestStoreUserRejectsUnusablePhones(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	storeExample(t, db)
	before := rows(t, db)

	for phone, want := range map[string]error{
		exampleUser().Phone: ErrPhoneTaken,
		"":                  ErrInvalidPhone,
		"0000000000":        ErrInvalidPhone,
		"00000000000":       ErrInvalidPhone,
		"900000000000":      ErrInvalidPhone,
		"00900000000000":    ErrInvalidPhone,
		"+90 000 000 00 00": ErrInvalidPhone,
		" +900000000000":    ErrInvalidPhone,
		"+900000000000\n":   ErrInvalidPhone,
		"+90000000000":      ErrInvalidPhone,
		"+9000000000000":    ErrInvalidPhone,
		"+440000000000":     ErrInvalidPhone,
		"+90000000000a":     ErrInvalidPhone,
		"+90٠٠٠٠٠٠٠٠٠٠":     ErrInvalidPhone,
	} {
		user := exampleUser()
		user.Email, user.Phone = "new@example.com", phone
		created, err := StoreUser(context.Background(), db, user)
		// Comparing with == also proves that nothing, such as the number, was added.
		if created || err != want {
			t.Errorf("StoreUser with phone %q = %v, %v, want %v", phone, created, err, want)
		}
	}
	if after := rows(t, db); after != before {
		t.Errorf("%d rows, want %d", after, before)
	}
}

func TestParallelUsersWithTheSamePhone(t *testing.T) {
	for _, tt := range []struct {
		name      string
		sameEmail bool
		wantErr   error // for all but the one that is stored
	}{{"different emails", false, ErrPhoneTaken}, {"same email", true, nil}} {
		t.Run(tt.name, func(t *testing.T) {
			db := testenv.Database(t, migrations.FS)
			const rounds, parallel = 25, 4
			var stored atomic.Int32
			for round := range rounds {
				var wg sync.WaitGroup
				start := make(chan struct{})
				for i := range parallel {
					user := exampleUser()
					user.Phone = fmt.Sprintf("+90%010d", round)
					user.Email = fmt.Sprintf("user.%d@example.com", round)
					if !tt.sameEmail {
						user.Email = fmt.Sprintf("user.%d.%d@example.com", round, i)
					}
					wg.Go(func() {
						<-start
						created, err := StoreUser(context.Background(), db, user)
						if created {
							stored.Add(1)
						} else if err != tt.wantErr {
							t.Errorf("StoreUser = %v, want %v", err, tt.wantErr)
						}
					})
				}
				close(start)
				wg.Wait()
			}
			if n := stored.Load(); n != rounds {
				t.Errorf("%d users stored, want %d", n, rounds)
			}
			if n := testenv.Count(t, db, `SELECT count(*) FROM outbox`); n != 2*rounds {
				t.Errorf("%d events, want %d", n, 2*rounds)
			}
		})
	}
}

func TestSetConsent(t *testing.T) {
	ctx := context.Background()
	db := testenv.Database(t, migrations.FS)
	id := storeExample(t, db)

	for _, step := range []struct {
		granted     bool
		wantVersion int64
		wantEvents  int
	}{{false, 2, 3}, {false, 2, 3}, {true, 3, 4}} {
		got, err := SetConsent(ctx, db, id, events.ChannelSMS, step.granted)
		if err != nil {
			t.Fatal(err)
		}
		if *got.Granted != step.granted || got.Version != step.wantVersion {
			t.Errorf("SetConsent(%v) = granted %v version %d, want version %d", step.granted, *got.Granted, got.Version, step.wantVersion)
		}
		if n := testenv.Count(t, db, `SELECT count(*) FROM outbox`); n != step.wantEvents {
			t.Errorf("%d events after SetConsent(%v), want %d", n, step.granted, step.wantEvents)
		}
	}
	if n := testenv.Count(t, db, `SELECT version FROM consents WHERE channel = 'email'`); n != 1 {
		t.Errorf("the other channel is at version %d, want 1", n)
	}
	if _, err := SetConsent(ctx, db, id+1, events.ChannelSMS, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: %v, want ErrNotFound", err)
	}
}

func TestConcurrentChangesGiveConsecutiveVersions(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	id := storeExample(t, db)

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if _, err := SetConsent(context.Background(), db, id, events.ChannelSMS, i%2 == 0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	const sms = ` FROM outbox WHERE payload->>'channel' = 'sms'`
	last := testenv.Count(t, db, `SELECT version FROM consents WHERE channel = 'sms'`)
	if last < 2 {
		t.Fatal("nothing changed")
	}
	if n := testenv.Count(t, db, `SELECT count(*)`+sms); n != last {
		t.Errorf("%d events for %d versions", n, last)
	}
	if n := testenv.Count(t, db, `SELECT count(DISTINCT (payload->>'version')::int)`+sms); n != last {
		t.Errorf("%d different versions, want %d", n, last)
	}
	// It starts granted and every version flips it, so odd versions are granted.
	if n := testenv.Count(t, db, `SELECT count(*)`+sms+` AND (payload->>'granted')::bool <> ((payload->>'version')::int % 2 = 1)`); n != 0 {
		t.Errorf("%d events carry the wrong value", n)
	}
}

func TestConsentEndpoint(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	if id := storeExample(t, db); id != 1 {
		t.Fatalf("first user has ID %d", id)
	}
	mux := http.NewServeMux()
	Register(mux, db)

	for _, tt := range []struct {
		name, path, body string
		wantStatus       int
		wantBody         string
	}{
		{"withdraw", "/api/users/1/consents/sms", `{"granted":false}`, 200, `{"user_id":1,"channel":"sms","granted":false,"version":2}`},
		{"same value", "/api/users/1/consents/sms", `{"granted":false}`, 200, `{"user_id":1,"channel":"sms","granted":false,"version":2}`},
		{"unknown user", "/api/users/2/consents/sms", `{"granted":false}`, 404, ""},
		{"invalid user", "/api/users/x/consents/sms", `{"granted":false}`, 400, ""},
		{"invalid channel", "/api/users/1/consents/fax", `{"granted":false}`, 400, ""},
		{"empty body", "/api/users/1/consents/email", ``, 400, ""},
		{"missing value", "/api/users/1/consents/email", `{}`, 400, ""},
		{"wrong type", "/api/users/1/consents/email", `{"granted":"no"}`, 400, ""},
		{"unknown field", "/api/users/1/consents/email", `{"granted":false,"version":9}`, 400, ""},
		{"trailing data", "/api/users/1/consents/email", `{"granted":false} {}`, 400, ""},
		{"too large", "/api/users/1/consents/email", strings.Repeat(" ", maxBodyBytes) + `{"granted":false}`, 400, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(http.MethodPut, tt.path, strings.NewReader(tt.body)))
			if response.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", response.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(response.Body.String()); tt.wantBody != "" && got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
	if n := testenv.Count(t, db, `SELECT version FROM consents WHERE channel = 'email'`); n != 1 {
		t.Errorf("a rejected request changed the consent to version %d", n)
	}
}
