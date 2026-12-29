package seed

import (
	"context"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

// sample is the audience of the sample brief.
const sample = ` FROM users u WHERE u.city = 'İstanbul'
	AND EXISTS (SELECT FROM cart_additions c WHERE c.user_id = u.id AND c.added_at >= now() - interval '30 days')
	AND NOT EXISTS (SELECT FROM purchases p WHERE p.user_id = u.id AND p.purchased_at >= now() - interval '30 days')`

func run(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	if err := Run(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, db *pgxpool.Pool, what, sql string, ok func(int) bool) {
	t.Helper()
	if n := testenv.Count(t, db, sql); !ok(n) {
		t.Errorf("%s: %d", what, n)
	}
}

func TestSameUsersOnEveryCall(t *testing.T) {
	now := time.Now()
	if !reflect.DeepEqual(users(now), users(now)) {
		t.Error("the users differ")
	}
}

func TestRun(t *testing.T) {
	ctx := context.Background()
	db := testenv.Database(t, migrations.FS)
	run(t, db)

	exactly := func(want int) func(int) bool { return func(n int) bool { return n == want } }
	atLeast := func(want int) func(int) bool { return func(n int) bool { return n >= want } }
	check(t, db, "users", `SELECT count(*) FROM users`, exactly(userCount))
	check(t, db, "consent events", `SELECT count(*) FROM outbox`, exactly(2*userCount))
	check(t, db, "distinct emails", `SELECT count(DISTINCT lower(email)) FROM users`, exactly(userCount))
	check(t, db, "distinct phones", `SELECT count(DISTINCT phone) FROM users`, exactly(userCount))
	check(t, db, "emails outside example.com", `SELECT count(*) FROM users WHERE email !~ '^[a-z.0-9]+@example\.com$'`, exactly(0))
	check(t, db, "short first names", `SELECT count(*) FROM users WHERE char_length(first_name) <= 3`, atLeast(100))
	check(t, db, "long first names", `SELECT count(*) FROM users WHERE char_length(first_name) >= 15`, atLeast(30))
	check(t, db, "sample audience", `SELECT count(*)`+sample, atLeast(100))
	for _, sms := range []string{"true", "false"} {
		for _, email := range []string{"true", "false"} {
			check(t, db, "sample audience with sms="+sms+" email="+email, `SELECT count(*)`+sample+`
				AND EXISTS (SELECT FROM consents WHERE user_id = u.id AND channel = 'sms' AND granted = `+sms+`)
				AND EXISTS (SELECT FROM consents WHERE user_id = u.id AND channel = 'email' AND granted = `+email+`)`, atLeast(10))
		}
	}

	// A second run must not restore a withdrawn consent or change anything else.
	id := testenv.Count(t, db, `SELECT min(user_id) FROM consents WHERE channel = 'sms' AND granted`)
	if _, err := audience.SetConsent(ctx, db, int64(id), events.ChannelSMS, false); err != nil {
		t.Fatal(err)
	}
	const state = `SELECT md5(concat(
		(SELECT json_agg(t ORDER BY id) FROM users t),
		(SELECT json_agg(t ORDER BY user_id, channel) FROM consents t),
		(SELECT json_agg(t ORDER BY id) FROM cart_additions t),
		(SELECT json_agg(t ORDER BY id) FROM purchases t),
		(SELECT json_agg(t ORDER BY id) FROM outbox t),
		(SELECT json_agg(t) FROM seed_run t)))`
	var before, after string
	if err := db.QueryRow(ctx, state).Scan(&before); err != nil {
		t.Fatal(err)
	}
	run(t, db)
	if err := db.QueryRow(ctx, state).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Error("the second run changed the data")
	}
}

func TestUniquePhoneMigrationKeepsSeededUsers(t *testing.T) {
	ctx := context.Background()
	before := fstest.MapFS{}
	for _, name := range []string{"00001_users_and_consents.sql", "00002_seed_run.sql"} {
		sql, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = &fstest.MapFile{Data: sql}
	}
	db := testenv.Database(t, before)
	run(t, db)

	if err := migrate.Up(ctx, db.Config().ConnString(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	check(t, db, "users", `SELECT count(*) FROM users`, func(n int) bool { return n == userCount })
	for _, phone := range []string{"+900000000001", "00000000001"} { // taken, and the same in another spelling
		if _, err := db.Exec(ctx, `UPDATE users SET phone = $1 WHERE phone = '+900000000002'`, phone); err == nil {
			t.Errorf("the database accepts the phone %s for a second user", phone)
		}
	}
}

func TestInterruptedRunCompletes(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	execute := func(sql string) {
		t.Helper()
		if _, err := db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	execute(`
		CREATE FUNCTION fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'failure'; END $$;
		CREATE TRIGGER fail BEFORE INSERT ON users FOR EACH ROW
			WHEN (NEW.phone = '+900000001001') EXECUTE FUNCTION fail()`)
	if err := Run(context.Background(), db); err == nil {
		t.Fatal("Run succeeded, want an error")
	}
	check(t, db, "users before the failure", `SELECT count(*) FROM users`, func(n int) bool { return n == 1000 })

	// As if the first run had been ten days ago.
	execute(`DROP TRIGGER fail ON users; UPDATE seed_run SET started_at = started_at - interval '10 days'`)
	run(t, db)

	check(t, db, "users", `SELECT count(*) FROM users`, func(n int) bool { return n == userCount })
	check(t, db, "consent events", `SELECT count(*) FROM outbox`, func(n int) bool { return n == 2*userCount })
	check(t, db, "resumed history dated after the first run", `
		SELECT count(*) FROM (
			SELECT user_id, added_at AS at FROM cart_additions
			UNION ALL SELECT user_id, purchased_at FROM purchases
		) h JOIN users u ON u.id = h.user_id, seed_run s
		WHERE u.phone > '+900000001000' AND h.at > s.started_at`, func(n int) bool { return n == 0 })
}
