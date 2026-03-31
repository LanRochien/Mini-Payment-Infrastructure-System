package main

import (
	"os"
	"testing"
)

func TestRunMissingMySQLDSN(t *testing.T) {
	_ = os.Setenv("STORE_BACKEND", "mysql")
	_ = os.Unsetenv("MYSQL_DSN")
	defer func() {
		_ = os.Unsetenv("STORE_BACKEND")
	}()

	err := run()
	if err == nil {
		t.Fatalf("expected error for missing mysql dsn")
	}
}

func TestRunMissingRabbitURL(t *testing.T) {
	_ = os.Unsetenv("STORE_BACKEND")
	_ = os.Setenv("ENABLE_RABBITMQ", "true")
	_ = os.Unsetenv("RABBITMQ_URL")
	defer func() {
		_ = os.Unsetenv("ENABLE_RABBITMQ")
	}()

	err := run()
	if err == nil {
		t.Fatalf("expected error for missing rabbitmq url")
	}
}

func TestRunInvalidRabbitURL(t *testing.T) {
	_ = os.Unsetenv("STORE_BACKEND")
	_ = os.Setenv("ENABLE_RABBITMQ", "true")
	_ = os.Setenv("RABBITMQ_URL", "amqp://invalid-url")
	defer func() {
		_ = os.Unsetenv("ENABLE_RABBITMQ")
		_ = os.Unsetenv("RABBITMQ_URL")
	}()

	err := run()
	if err == nil {
		t.Fatalf("expected error for invalid rabbitmq url")
	}
}
