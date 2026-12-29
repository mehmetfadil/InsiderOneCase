package migrations_test

import (
	"context"
	"testing"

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
