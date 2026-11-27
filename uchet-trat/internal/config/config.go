package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port, DBPath, RemoteURL, RemoteToken string
	SessionSecret                        []byte
	SecureCookie                         bool
	Location                             *time.Location
}

func Load(serverless bool) (Config, error) {
	if !serverless {
		if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
			return Config{}, fmt.Errorf("прочитать .env: %w", err)
		}
	}

	c := Config{
		Port: os.Getenv("PORT"), DBPath: os.Getenv("DB_PATH"),
		SessionSecret: []byte(os.Getenv("SESSION_SECRET")),
		RemoteURL:     os.Getenv("TURSO_DATABASE_URL"), RemoteToken: os.Getenv("TURSO_AUTH_TOKEN"),
		SecureCookie: serverless,
	}
	if len(c.SessionSecret) < 32 {
		return c, fmt.Errorf("SESSION_SECRET должен содержать не меньше 32 байт")
	}
	port, err := strconv.Atoi(c.Port)
	if err != nil || port < 1 || port > 65535 {
		return c, fmt.Errorf("PORT должен быть номером порта от 1 до 65535")
	}
	if !serverless {
		if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
			c.SecureCookie, err = strconv.ParseBool(raw)
			if err != nil {
				return c, fmt.Errorf("COOKIE_SECURE: %w", err)
			}
		}
	}
	if serverless || c.RemoteURL != "" || c.RemoteToken != "" {
		if !strings.HasPrefix(c.RemoteURL, "libsql://") && !strings.HasPrefix(c.RemoteURL, "https://") {
			return c, fmt.Errorf("TURSO_DATABASE_URL должен начинаться с libsql:// или https://")
		}
		if c.RemoteToken == "" {
			return c, fmt.Errorf("требуется TURSO_AUTH_TOKEN")
		}
	} else if c.DBPath == "" {
		return c, fmt.Errorf("требуется DB_PATH")
	}

	tz := os.Getenv("TZ")
	if tz == "" {
		tz = "UTC"
	}
	c.Location, err = time.LoadLocation(tz)
	if err != nil {
		return c, fmt.Errorf("TZ: %w", err)
	}
	return c, nil
}
