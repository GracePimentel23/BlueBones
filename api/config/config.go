// api/config/config.go
//
// Reads .env, then lets real environment variables override it. Builds the
// MySQL connection string with every connection set to UTC. Node reads the
// same .env, so both services always agree on settings.
//
// config stuff. reads env vars plus the .env file in the project root
// (node reads the same .env so both sides stay in sync)
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr           string
	DBUser         string
	DBPassword     string
	DBHost         string
	DBPort         string
	DBName         string
	ChatURL        string // node chat service, internal only
	InternalSecret string // go uses this to talk to node
	TokenSecret    string // for signing the register tokens
	CookieSecure   bool
	AllowedOrigins []string
	TemplateDir    string
	PublicDir      string

	SessionTTL      time.Duration
	RegTokenTTL     time.Duration
	ChallengeTTL    time.Duration
	LoginMaxFails   int
	LoginFailWindow time.Duration
}

// Load reads .env first, then real env vars override it
func Load(envFile string) (*Config, error) {
	if err := loadDotEnv(envFile); err != nil {
		return nil, err
	} else {
		c := &Config{
			Addr:           get("API_ADDR", ":8080"),
			DBUser:         get("DB_USER", "dominoes_app"),
			DBPassword:     get("DB_PASSWORD", ""),
			DBHost:         get("DB_HOST", "127.0.0.1"),
			DBPort:         get("DB_PORT", "3306"),
			DBName:         get("DB_NAME", "dominoes"),
			ChatURL:        get("CHAT_URL", "http://127.0.0.1:8081"),
			InternalSecret: get("INTERNAL_SECRET", ""),
			TokenSecret:    get("TOKEN_SECRET", ""),
			CookieSecure:   get("COOKIE_SECURE", "false") == "true",
			AllowedOrigins: splitList(get("ALLOWED_ORIGINS", "http://localhost:8080,http://127.0.0.1:8080")),
			TemplateDir:    get("TEMPLATE_DIR", "api/templates"),
			PublicDir:      get("PUBLIC_DIR", "public"),

			SessionTTL:      2 * time.Hour,
			RegTokenTTL:     15 * time.Minute,
			ChallengeTTL:    60 * time.Second,
			LoginMaxFails:   atoi(get("LOGIN_MAX_FAILS", "5"), 5),
			LoginFailWindow: 5 * time.Minute,
		}
		if len(c.InternalSecret) < 16 || len(c.TokenSecret) < 16 {
			return nil, fmt.Errorf("INTERNAL_SECRET and TOKEN_SECRET must be set (16+ chars); copy .env.example to .env")
		} else {
			return c, nil
		}
	}
}

// DSN builds the mysql connection string. everything stays in UTC
func (c *Config) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&loc=UTC&time_zone=%%27%%2B00%%3A00%%27&charset=utf8mb4&collation=utf8mb4_unicode_ci",
		c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName)
}

// get returns the env var, or def if it is missing or empty
func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	} else {
		return def
	}
}

// atoi parses a positive number and falls back to def if it is bad or <= 0
func atoi(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return def
	} else {
		return n
	}
}

// splitList turns "a, b,c" into [a b c] and skips blank entries
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// loadDotEnv reads KEY=VALUE lines but won't overwrite anything already set.
// if there's no .env file it just skips it
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	} else {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			} else {
				k, v, ok := strings.Cut(line, "=")
				if !ok {
					continue
				} else {
					k = strings.TrimSpace(k)
					v = strings.Trim(strings.TrimSpace(v), `"'`)
					if _, exists := os.LookupEnv(k); !exists {
						os.Setenv(k, v)
					}
				}
			}
		}
		return sc.Err()
	}
}
