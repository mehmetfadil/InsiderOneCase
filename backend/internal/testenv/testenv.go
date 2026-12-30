// Package testenv gives each test its own database and RabbitMQ virtual host on
// the real servers that "make test" starts.
package testenv

import (
	"context"
	"crypto/rand"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
)

// DatabaseURL creates an empty database that is dropped after the test.
func DatabaseURL(t *testing.T) string {
	t.Helper()
	server := serverURL(t, "TEST_POSTGRES_URL")
	name := randomName()
	execute := func(sql string) {
		conn, err := pgx.Connect(context.Background(), server.String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	execute("CREATE DATABASE " + name)
	t.Cleanup(func() { execute("DROP DATABASE " + name + " WITH (FORCE)") })
	return server.JoinPath(name).String()
}

// Database creates a migrated database and a pool for it.
func Database(t *testing.T, migrations fs.FS) *pgxpool.Pool {
	t.Helper()
	databaseURL := DatabaseURL(t)
	if err := migrate.Up(context.Background(), databaseURL, migrations); err != nil {
		t.Fatal(err)
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

// RabbitMQURL creates an empty virtual host that is deleted after the test.
func RabbitMQURL(t *testing.T) string {
	t.Helper()
	server := serverURL(t, "TEST_RABBITMQ_URL")
	name := randomName()
	request := func(method string) {
		req, err := http.NewRequest(method, "http://"+server.Hostname()+":15672/api/vhosts/"+name, nil)
		if err != nil {
			t.Fatal(err)
		}
		// The server closes idle connections, which can hit a request that reuses one.
		req.Close = true
		password, _ := server.User.Password()
		req.SetBasicAuth(server.User.Username(), password)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s virtual host: %s", method, resp.Status)
		}
	}
	request(http.MethodPut)
	t.Cleanup(func() { request(http.MethodDelete) })
	return server.JoinPath(name).String()
}

// Channel opens a plain channel for a test to publish or read messages with.
func Channel(t *testing.T, rabbitMQURL string) *amqp.Channel {
	t.Helper()
	conn, err := amqp.Dial(rabbitMQURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// Eventually waits until condition is true.
func Eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !condition(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
	}
}

// Count returns the single number that a query yields.
func Count(t *testing.T, db *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func serverURL(t *testing.T, variable string) *url.URL {
	t.Helper()
	value := os.Getenv(variable)
	if value == "" {
		t.Fatalf("%s is not set: run the tests with \"make test\"", variable)
	}
	server, err := url.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func randomName() string {
	return "test_" + strings.ToLower(rand.Text())
}
