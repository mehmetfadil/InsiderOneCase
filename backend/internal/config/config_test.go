package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://db")
	t.Setenv("RABBITMQ_URL", "amqp://mq")

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := (Config{DatabaseURL: "postgres://db", RabbitMQURL: "amqp://mq"}); got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadReportsEveryMissingVariable(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("RABBITMQ_URL", "")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() succeeded without configuration")
	}
	for _, name := range []string{"DATABASE_URL", "RABBITMQ_URL"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
}
