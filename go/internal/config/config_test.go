package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{
		"ASPNETCORE_ENVIRONMENT", "SANTA_GO_ADDR", "DATABASE_URL",
		"ConnectionStrings__DefaultConnection", "SANTA_GO_SECURE_COOKIES",
		"SANTA_GO_SESSION_TTL", "SANTA_GO_REQUEST_LIMIT", "SANTA_GO_DRAW_CONCURRENCY",
		"SANTA_GO_RATE_LIMIT", "SANTA_GO_RATE_WINDOW", "SANTA_GO_SHUTDOWN_TIMEOUT",
		"SANTA_GO_DB_MAX_OPEN_CONNS", "SANTA_GO_DB_MAX_IDLE_CONNS",
	} {
		t.Setenv(key, "")
		if key == "DATABASE_URL" || key == "ConnectionStrings__DefaultConnection" {
			_ = os.Unsetenv(key)
		}
	}
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Testing")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":5080" || cfg.SessionTTL != 8*time.Hour || cfg.RequestLimit != 1<<20 || cfg.DrawConcurrency != 2 || cfg.RateLimit != 20 || cfg.RateWindow != time.Minute || cfg.ShutdownTimeout != 10*time.Second || cfg.MaxHeaderBytes != 16384 || cfg.MaxInFlightRequests != 256 || cfg.DBMaxOpenConns != 8 || cfg.DBMaxIdleConns != 4 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadOverridesAndRejectsInvalidValues(t *testing.T) {
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Testing")
	t.Setenv("SANTA_GO_ADDR", "127.0.0.1:6000")
	t.Setenv("SANTA_GO_SECURE_COOKIES", "true")
	t.Setenv("SANTA_GO_SESSION_TTL", "2h")
	t.Setenv("SANTA_GO_REQUEST_LIMIT", "2048")
	t.Setenv("SANTA_GO_DRAW_CONCURRENCY", "4")
	t.Setenv("SANTA_GO_RATE_LIMIT", "7")
	t.Setenv("SANTA_GO_RATE_WINDOW", "30s")
	t.Setenv("SANTA_GO_SHUTDOWN_TIMEOUT", "3s")
	t.Setenv("SANTA_GO_DB_MAX_OPEN_CONNS", "6")
	t.Setenv("SANTA_GO_DB_MAX_IDLE_CONNS", "3")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:6000" || !cfg.SecureCookies || cfg.SessionTTL != 2*time.Hour || cfg.RequestLimit != 2048 || cfg.DrawConcurrency != 4 || cfg.RateLimit != 7 || cfg.RateWindow != 30*time.Second || cfg.ShutdownTimeout != 3*time.Second || cfg.DBMaxOpenConns != 6 || cfg.DBMaxIdleConns != 3 {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
	for _, tc := range []struct{ name, key, value string }{
		{"bad duration", "SANTA_GO_SESSION_TTL", "nope"}, {"zero body", "SANTA_GO_REQUEST_LIMIT", "0"}, {"negative concurrency", "SANTA_GO_DRAW_CONCURRENCY", "-1"}, {"zero rate", "SANTA_GO_RATE_LIMIT", "0"}, {"zero window", "SANTA_GO_RATE_WINDOW", "0s"},
		{"idle exceeds open", "SANTA_GO_DB_MAX_IDLE_CONNS", "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() accepted %s=%q", tc.key, tc.value)
			}
		})
	}
}

func TestLoadRejectsRemainingInvalidOverrides(t *testing.T) {
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Testing")
	for _, tc := range []struct{ key, value string }{
		{"SANTA_GO_SECURE_COOKIES", "not-bool"},
		{"SANTA_GO_MAX_HEADER_BYTES", "0"},
		{"SANTA_GO_MAX_IN_FLIGHT_REQUESTS", "0"},
		{"SANTA_GO_DB_MAX_OPEN_CONNS", "bad"},
		{"SANTA_GO_READ_HEADER_TIMEOUT", "bad"},
		{"SANTA_GO_READ_TIMEOUT", "0s"},
		{"SANTA_GO_WRITE_TIMEOUT", "-1s"},
		{"SANTA_GO_IDLE_TIMEOUT", "bad"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load accepted %s=%q", tc.key, tc.value)
			}
		})
	}
}

func TestProductionFailsClosed(t *testing.T) {
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Production")
	t.Setenv("SANTA_GO_SECURE_COOKIES", "false")
	t.Setenv("SANTA_GO_PUBLIC_ORIGIN", "")
	if _, err := Load(); err == nil {
		t.Fatal("Production accepted insecure default")
	}
	t.Setenv("SANTA_GO_SECURE_COOKIES", "true")
	if _, err := Load(); err == nil {
		t.Fatal("Production accepted missing public origin")
	}
	t.Setenv("SANTA_GO_PUBLIC_ORIGIN", "https://santa.example")
	t.Setenv("SANTA_GO_TRUSTED_PROXIES", "10.0.0.0/24,192.0.2.10")
	cfg, err := Load()
	if err != nil || len(cfg.TrustedProxies) != 2 {
		t.Fatalf("production config: cfg=%+v err=%v", cfg, err)
	}
}

func TestInvalidTrustedProxyAndOrigin(t *testing.T) {
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Testing")
	for key, value := range map[string]string{
		"SANTA_GO_TRUSTED_PROXIES": "not-an-ip",
		"SANTA_GO_PUBLIC_ORIGIN":   "https://example.com/path",
	} {
		t.Setenv(key, value)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted %s=%q", key, value)
		}
		t.Setenv(key, "")
	}
}

func TestOriginAndProxyEdgeCases(t *testing.T) {
	t.Setenv("ASPNETCORE_ENVIRONMENT", "Testing")
	for _, origin := range []string{
		"ftp://santa.example",
		"https://santa.example/path",
		"https://santa.example?query=1",
		"https://santa.example#fragment",
	} {
		t.Setenv("SANTA_GO_PUBLIC_ORIGIN", origin)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid origin %q", origin)
		}
	}
	for _, proxies := range []string{"10.0.0.1,", ",10.0.0.1", "10.0.0.0/33"} {
		t.Setenv("SANTA_GO_PUBLIC_ORIGIN", "")
		t.Setenv("SANTA_GO_TRUSTED_PROXIES", proxies)
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid proxies %q", proxies)
		}
	}
}
