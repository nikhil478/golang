package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr, DatabaseURL string
	DBPoolMaxConns        int32
	DBPoolMinConns        int32
	DBPoolMaxConnLifetime time.Duration
}

func Load() (Config, error) {
	maxConns, err := envInt32("DB_POOL_MAX_CONNS", 20)
	if err != nil {
		return Config{}, err
	}
	minConns, err := envInt32("DB_POOL_MIN_CONNS", 2)
	if err != nil {
		return Config{}, err
	}
	if maxConns <= 0 {
		return Config{}, fmt.Errorf("DB_POOL_MAX_CONNS must be greater than zero")
	}
	if minConns < 0 || minConns > maxConns {
		return Config{}, fmt.Errorf("DB_POOL_MIN_CONNS must be between zero and DB_POOL_MAX_CONNS")
	}
	maxConnLifetime, err := envDuration("DB_POOL_MAX_CONN_LIFETIME", time.Hour)
	if err != nil {
		return Config{}, err
	}
	if maxConnLifetime <= 0 {
		return Config{}, fmt.Errorf("DB_POOL_MAX_CONN_LIFETIME must be greater than zero")
	}

	return Config{
		HTTPAddr:              env("HTTP_ADDR", ":8080"),
		DatabaseURL:           env("DATABASE_URL", "postgres://app:appsecret@postgres:5432/tasks?sslmode=disable"),
		DBPoolMaxConns:        maxConns,
		DBPoolMinConns:        minConns,
		DBPoolMaxConnLifetime: maxConnLifetime,
	}, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt32(key string, fallback int32) (int32, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be a 32-bit integer: %w", key, err)
	}
	return int32(parsed), nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid duration: %w", key, err)
	}
	return duration, nil
}
