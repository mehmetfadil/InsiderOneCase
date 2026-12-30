package migrations_test

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

func TestMigratingAgainKeepsTheData(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	if _, err := db.Exec(context.Background(),
		`INSERT INTO users (first_name, last_name, email, phone, city) VALUES ('A', 'B', 'a@example.com', '+900000000000', 'Izmir')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(context.Background(), db.Config().ConnString(), migrations.FS); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM users`); n != 1 {
		t.Errorf("%d rows after the second run, want 1", n)
	}
}

func TestOutboxMigrationKeepsOnlyUnpublishedEvents(t *testing.T) {
	ctx := context.Background()
	before := fstest.MapFS{}
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name < "00006_outbox_without_published.sql" {
			content, err := fs.ReadFile(migrations.FS, name)
			if err != nil {
				t.Fatal(err)
			}
			before[name] = &fstest.MapFile{Data: content}
		}
	}
	db := testenv.Database(t, before)
	if _, err := db.Exec(ctx, `INSERT INTO outbox (routing_key, payload, published_at) VALUES ('a', '1', now()), ('a', '2', NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(ctx, db.Config().ConnString(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	if n := testenv.Count(t, db, `SELECT sum(payload::int) FROM outbox`); n != 2 {
		t.Errorf("the events that are left add up to %d, want 2", n)
	}
}
