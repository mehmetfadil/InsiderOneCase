package migrate_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
)

func TestUpRollsBackAFailedMigration(t *testing.T) {
	databaseURL := testenv.DatabaseURL(t)
	file := func(sql string) fstest.MapFS {
		return fstest.MapFS{"00001_a.sql": {Data: []byte("-- +goose Up\n" + sql)}}
	}
	if err := migrate.Up(context.Background(), databaseURL, file("CREATE TABLE a (); CREATE TABLE a ();")); err == nil {
		t.Fatal("a broken migration succeeded")
	}
	// Succeeds only if nothing of the failed attempt is left.
	if err := migrate.Up(context.Background(), databaseURL, file("CREATE TABLE a ();")); err != nil {
		t.Fatal(err)
	}
}
