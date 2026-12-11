package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Host           string
	Port           int
	Username       string
	Password       string
	Database       string
	SSLMode        string
	ConnectTimeout time.Duration
}

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	port, err := strconv.Atoi(strings.TrimSpace(os.Getenv("DATABASE_PORT")))
	if err != nil || port < 1 || port > 65535 {
		return Config{}, errors.New("DATABASE_PORT must be an integer between 1 and 65535")
	}

	config := Config{
		Host:           strings.TrimSpace(os.Getenv("DATABASE_HOST")),
		Port:           port,
		Username:       strings.TrimSpace(os.Getenv("DATABASE_USERNAME")),
		Password:       os.Getenv("DATABASE_PASSWORD"),
		Database:       strings.TrimSpace(os.Getenv("DATABASE_NAME")),
		SSLMode:        strings.TrimSpace(os.Getenv("DATABASE_SSLMODE")),
		ConnectTimeout: 5 * time.Second,
	}
	if config.SSLMode == "" {
		config.SSLMode = "verify-full"
	}
	if raw := strings.TrimSpace(os.Getenv("DATABASE_CONNECT_TIMEOUT")); raw != "" {
		config.ConnectTimeout, err = time.ParseDuration(raw)
		if err != nil || config.ConnectTimeout <= 0 {
			return Config{}, errors.New("DATABASE_CONNECT_TIMEOUT must be a positive duration, such as 5s")
		}
	}
	if config.Host == "" || config.Username == "" || config.Database == "" {
		return Config{}, errors.New("DATABASE_HOST, DATABASE_USERNAME, and DATABASE_NAME are required")
	}
	if !validSSLMode(config.SSLMode) {
		return Config{}, errors.New("DATABASE_SSLMODE must be disable, allow, prefer, require, verify-ca, or verify-full")
	}
	return config, nil
}

func validSSLMode(mode string) bool {
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return true
	default:
		return false
	}
}
