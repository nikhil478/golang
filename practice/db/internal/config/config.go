package config

import "os"

type Config struct{ HTTPAddr, DatabaseURL string }

func Load() Config {
	return Config{HTTPAddr: env("HTTP_ADDR", ":8080"), DatabaseURL: env("DATABASE_URL", "postgres://app:appsecret@postgres:5432/tasks?sslmode=disable")}
}
func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
