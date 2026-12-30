// Package config reads the settings shared by the services from the environment.
package config

import (
	"errors"
	"fmt"
	"os"
)

// Config holds the connection settings of a service.
type Config struct {
	DatabaseURL string
	RabbitMQURL string
}

// Load reads the configuration and reports every missing variable at once.
func Load() (Config, error) {
	databaseURL, dbErr := Required("DATABASE_URL")
	rabbitMQURL, mqErr := Required("RABBITMQ_URL")
	return Config{DatabaseURL: databaseURL, RabbitMQURL: rabbitMQURL}, errors.Join(dbErr, mqErr)
}

// Required reads a variable that must not be empty.
func Required(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("environment variable %s is required", name)
	}
	return value, nil
}
