// Package config loads ipmeld configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr          string        // IPMELD_ADDR, listen address, default ":8080"
	DataDir       string        // IPMELD_DATA_DIR, default "./data"
	Token         string        // IPMELD_TOKEN, admin token; empty disables admin endpoints
	RequireToken  bool          // IPMELD_REQUIRE_TOKEN, also require the token for query endpoints
	AutoUpdate    bool          // IPMELD_AUTO_UPDATE, default true
	UpdateOnStart bool          // IPMELD_UPDATE_ON_START, default true
	UpdateEvery   time.Duration // IPMELD_UPDATE_INTERVAL, default 24h
}

func envBool(key string, def bool) bool {
	v, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return def
	}
	return v
}

func Load() *Config {
	cfg := &Config{
		Addr:          ":8080",
		DataDir:       "./data",
		Token:         os.Getenv("IPMELD_TOKEN"),
		RequireToken:  envBool("IPMELD_REQUIRE_TOKEN", false),
		AutoUpdate:    envBool("IPMELD_AUTO_UPDATE", true),
		UpdateOnStart: envBool("IPMELD_UPDATE_ON_START", true),
		UpdateEvery:   24 * time.Hour,
	}
	if v := os.Getenv("IPMELD_ADDR"); v != "" {
		cfg.Addr = v
	}
	if v := os.Getenv("IPMELD_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("IPMELD_UPDATE_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Hour {
			cfg.UpdateEvery = d
		}
	}
	return cfg
}
