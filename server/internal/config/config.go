package config

import (
	"errors"
	"os"
	"strconv"
)

// Config holds validated runtime configuration loaded once at startup.
type Config struct {
	Port          int
	MongoURL      string
	JWTSecret     string
	JWTTTLSeconds int
}

// Load reads and validates environment variables.
func Load() (Config, error) {
	port := 4000
	if raw := os.Getenv("PORT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return Config{}, errors.New("PORT must be a positive integer")
		}
		port = n
	}
	mongoURL := os.Getenv("MONGO_URL")
	if mongoURL == "" {
		mongoURL = "mongodb://127.0.0.1:27017/changeboard"
	}
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		return Config{}, errors.New("JWT_SECRET must be at least 32 characters")
	}
	ttl := 3600
	if raw := os.Getenv("JWT_TTL_SECONDS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return Config{}, errors.New("JWT_TTL_SECONDS must be a positive integer")
		}
		ttl = n
	}
	return Config{
		Port:          port,
		MongoURL:      mongoURL,
		JWTSecret:     secret,
		JWTTTLSeconds: ttl,
	}, nil
}
