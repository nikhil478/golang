package config

import "testing"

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
