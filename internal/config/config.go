package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	defaultASNURL     = "https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-ASN.mmdb"
	defaultCityURL    = "https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-City.mmdb"
	defaultCountryURL = "https://github.com/P3TERX/GeoLite.mmdb/releases/latest/download/GeoLite2-Country.mmdb"
)

type Config struct {
	Host              string
	Port              int
	DataDir           string
	AutoUpdate        bool
	UpdateInterval    string
	MaxMindASNURL     string
	MaxMindCityURL    string
	MaxMindCountryURL string
	CacheEnabled      bool
	CacheTTL          time.Duration
	CacheMaxEntries   int
	LogLevel          string
}

// Load reads, validates, and prepares the application configuration.
func Load() (Config, error) {
	c := Config{
		Host:              env("HOST", "0.0.0.0"),
		DataDir:           env("DATA_DIR", "./data"),
		UpdateInterval:    env("UPDATE_INTERVAL", "0 3 * * 6"),
		MaxMindASNURL:     env("MAXMIND_ASN_DB_URL", defaultASNURL),
		MaxMindCityURL:    env("MAXMIND_CITY_DB_URL", defaultCityURL),
		MaxMindCountryURL: env("MAXMIND_COUNTRY_DB_URL", defaultCountryURL),
		LogLevel:          strings.ToLower(env("LOG_LEVEL", "info")),
	}
	var err error
	if c.Port, err = intEnv("PORT", 3000); err != nil || c.Port < 1 || c.Port > 65535 {
		return Config{}, fmt.Errorf("PORT must be between 1 and 65535")
	}
	if c.AutoUpdate, err = boolEnv("AUTO_UPDATE", true); err != nil {
		return Config{}, err
	}
	if c.CacheEnabled, err = boolEnv("CACHE_ENABLED", true); err != nil {
		return Config{}, err
	}
	if raw := strings.TrimSpace(env("CACHE_TTL", "1h")); raw != "" {
		if c.CacheTTL, err = time.ParseDuration(raw); err != nil || c.CacheTTL <= 0 {
			return Config{}, fmt.Errorf("CACHE_TTL must be a positive duration")
		}
	}
	if c.CacheMaxEntries, err = intEnv("CACHE_MAX_ENTRIES", 10000); err != nil || c.CacheMaxEntries < 1 {
		return Config{}, fmt.Errorf("CACHE_MAX_ENTRIES must be a positive integer")
	}
	if !map[string]bool{"debug": true, "info": true, "warn": true, "error": true}[c.LogLevel] {
		return Config{}, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error")
	}
	if _, err := cron.ParseStandard(c.UpdateInterval); err != nil {
		return Config{}, fmt.Errorf("UPDATE_INTERVAL is invalid: %w", err)
	}
	if err := os.MkdirAll(c.DataDir, 0o755); err != nil {
		return Config{}, fmt.Errorf("create DATA_DIR: %w", err)
	}
	return c, nil
}

func (c Config) DatabasePath(kind string) string {
	return filepath.Join(c.DataDir, map[string]string{"asn": "GeoLite2-ASN.mmdb", "city": "GeoLite2-City.mmdb", "country": "GeoLite2-Country.mmdb"}[kind])
}

func env(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func intEnv(key string, fallback int) (int, error) {
	value := env(key, strconv.Itoa(fallback))
	result, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return result, nil
}

func boolEnv(key string, fallback bool) (bool, error) {
	value := env(key, strconv.FormatBool(fallback))
	result, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return result, nil
}
