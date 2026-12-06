package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL, ListenAddr, Environment     string
	PublicOrigin                             string
	TrustedProxies                           []*net.IPNet
	SecureCookies                            bool
	SessionTTL, RateWindow, ShutdownTimeout  time.Duration
	ReadHeaderTimeout, ReadTimeout           time.Duration
	WriteTimeout, IdleTimeout                time.Duration
	RequestLimit, DrawConcurrency, RateLimit int
	MaxHeaderBytes, MaxInFlightRequests      int
	DBMaxOpenConns, DBMaxIdleConns           int
}

func Load() (Config, error) {
	env := os.Getenv("ASPNETCORE_ENVIRONMENT")
	if env == "" {
		env = "Production"
	}
	addr := os.Getenv("SANTA_GO_ADDR")
	if addr == "" {
		addr = ":5080"
	}
	db := os.Getenv("ConnectionStrings__DefaultConnection")
	if db == "" {
		db = os.Getenv("DATABASE_URL")
	}
	secure := env != "Development" && env != "Testing"
	if v, ok := os.LookupEnv("SANTA_GO_SECURE_COOKIES"); ok && v != "" {
		var err error
		secure, err = strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("SANTA_GO_SECURE_COOKIES: %w", err)
		}
	}
	cfg := Config{
		DatabaseURL: db, ListenAddr: addr, Environment: env, SecureCookies: secure,
		SessionTTL: 8 * time.Hour, RequestLimit: 1 << 20, DrawConcurrency: 2,
		RateLimit: 20, RateWindow: time.Minute, ShutdownTimeout: 10 * time.Second,
		MaxHeaderBytes: 16384, MaxInFlightRequests: 256,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		DBMaxOpenConns: 8, DBMaxIdleConns: 4,
	}
	var err error
	if cfg.SessionTTL, err = durationEnv("SANTA_GO_SESSION_TTL", cfg.SessionTTL); err != nil {
		return Config{}, err
	}
	if cfg.RateWindow, err = durationEnv("SANTA_GO_RATE_WINDOW", cfg.RateWindow); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationEnv("SANTA_GO_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if cfg.RequestLimit, err = positiveIntEnv("SANTA_GO_REQUEST_LIMIT", cfg.RequestLimit); err != nil {
		return Config{}, err
	}
	if cfg.DrawConcurrency, err = positiveIntEnv("SANTA_GO_DRAW_CONCURRENCY", cfg.DrawConcurrency); err != nil {
		return Config{}, err
	}
	if cfg.RateLimit, err = positiveIntEnv("SANTA_GO_RATE_LIMIT", cfg.RateLimit); err != nil {
		return Config{}, err
	}
	if cfg.MaxHeaderBytes, err = positiveIntEnv("SANTA_GO_MAX_HEADER_BYTES", cfg.MaxHeaderBytes); err != nil {
		return Config{}, err
	}
	if cfg.MaxInFlightRequests, err = positiveIntEnv("SANTA_GO_MAX_IN_FLIGHT_REQUESTS", cfg.MaxInFlightRequests); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxOpenConns, err = positiveIntEnv("SANTA_GO_DB_MAX_OPEN_CONNS", cfg.DBMaxOpenConns); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxIdleConns, err = positiveIntEnv("SANTA_GO_DB_MAX_IDLE_CONNS", cfg.DBMaxIdleConns); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxIdleConns > cfg.DBMaxOpenConns {
		return Config{}, fmt.Errorf("SANTA_GO_DB_MAX_IDLE_CONNS must not exceed SANTA_GO_DB_MAX_OPEN_CONNS")
	}
	for key, target := range map[string]*time.Duration{
		"SANTA_GO_READ_HEADER_TIMEOUT": &cfg.ReadHeaderTimeout,
		"SANTA_GO_READ_TIMEOUT":        &cfg.ReadTimeout,
		"SANTA_GO_WRITE_TIMEOUT":       &cfg.WriteTimeout,
		"SANTA_GO_IDLE_TIMEOUT":        &cfg.IdleTimeout,
	} {
		if *target, err = durationEnv(key, *target); err != nil {
			return Config{}, err
		}
	}
	cfg.PublicOrigin = os.Getenv("SANTA_GO_PUBLIC_ORIGIN")
	if cfg.PublicOrigin != "" {
		u, e := parseOrigin(cfg.PublicOrigin)
		if e != nil {
			return Config{}, fmt.Errorf("SANTA_GO_PUBLIC_ORIGIN: %w", e)
		}
		cfg.PublicOrigin = u
	}
	cfg.TrustedProxies, err = parseTrustedProxies(os.Getenv("SANTA_GO_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	if env == "Production" && (!cfg.SecureCookies || cfg.PublicOrigin == "") {
		return Config{}, fmt.Errorf("Production requires secure cookies and SANTA_GO_PUBLIC_ORIGIN")
	}
	return cfg, nil
}

func parseOrigin(value string) (string, error) {
	u, err := neturlParse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("must be an exact http(s) origin")
	}
	return u.Scheme + "://" + u.Host, nil
}

func parseTrustedProxies(raw string) ([]*net.IPNet, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var result []*net.IPNet
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, fmt.Errorf("SANTA_GO_TRUSTED_PROXIES: empty entry")
		}
		if ip := net.ParseIP(value); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
				ip = ip.To4()
			}
			result = append(result, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return nil, fmt.Errorf("SANTA_GO_TRUSTED_PROXIES: invalid %q", value)
		}
		result = append(result, network)
	}
	return result, nil
}

// neturlParse is a variable to keep origin parsing small and testable.
var neturlParse = func(value string) (*url.URL, error) { return url.Parse(value) }

func durationEnv(key string, fallback time.Duration) (time.Duration, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		if err == nil {
			err = fmt.Errorf("must be positive")
		}
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func positiveIntEnv(key string, fallback int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		if err == nil {
			err = fmt.Errorf("must be positive")
		}
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}
