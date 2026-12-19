package config

import (
	"testing"
	"time"
)

func TestLoadPoolSizing(t *testing.T) {
	tests := []struct {
		name      string
		maxConns  string
		minConns  string
		wantMax   int32
		wantMin   int32
		wantError bool
	}{
		{name: "defaults", maxConns: "", minConns: "", wantMax: 20, wantMin: 2},
		{name: "configured", maxConns: "8", minConns: "3", wantMax: 8, wantMin: 3},
		{name: "zero maximum", maxConns: "0", minConns: "0", wantError: true},
		{name: "minimum above maximum", maxConns: "2", minConns: "3", wantError: true},
		{name: "invalid maximum", maxConns: "many", minConns: "1", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DB_POOL_MAX_CONNS", tt.maxConns)
			t.Setenv("DB_POOL_MIN_CONNS", tt.minConns)

			cfg, err := Load()
			if (err != nil) != tt.wantError {
				t.Fatalf("Load() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && (cfg.DBPoolMaxConns != tt.wantMax || cfg.DBPoolMinConns != tt.wantMin) {
				t.Fatalf("Load() pool sizing = (%d, %d), want (%d, %d)", cfg.DBPoolMaxConns, cfg.DBPoolMinConns, tt.wantMax, tt.wantMin)
			}
		})
	}
}

func TestLoadPoolMaxConnLifetime(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		want      time.Duration
		wantError bool
	}{
		{name: "default", value: "", want: time.Hour},
		{name: "configured", value: "30s", want: 30 * time.Second},
		{name: "invalid", value: "soon", wantError: true},
		{name: "zero", value: "0s", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DB_POOL_MAX_CONNS", "20")
			t.Setenv("DB_POOL_MIN_CONNS", "2")
			t.Setenv("DB_POOL_MAX_CONN_LIFETIME", tt.value)

			cfg, err := Load()
			if (err != nil) != tt.wantError {
				t.Fatalf("Load() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && cfg.DBPoolMaxConnLifetime != tt.want {
				t.Fatalf("Load() lifetime = %s, want %s", cfg.DBPoolMaxConnLifetime, tt.want)
			}
		})
	}
}
