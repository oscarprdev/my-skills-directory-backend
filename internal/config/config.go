// Package config loads runtime settings from the environment and an optional .env file.
package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Config holds every setting the API needs at startup.
type Config struct {
	Port            string
	PublicURL       string
	SkillsDir       string
	CatalogPath     string
	DataDir         string
	AllowedOrigin   string
	AnthropicAPIKey string
	AnthropicModel  string
	GitHubToken     string
	AuthURL         string   // Auth Manager; empty runs the API open, with one shared workspace
	AuthAppID       string   // this app's slug in Auth Manager
	OwnerEmails     []string // users who work in SKILLS_DIR; everybody else gets a private workspace
	LinkSecret      string   // signs private install links; empty uses a random key per process
}

// Load reads .env files (without overriding real environment variables) and builds a Config.
func Load() (Config, error) {
	loadDotEnv(".env")

	skillsDir, err := absPath(env("SKILLS_DIR", "./skills"))
	if err != nil {
		return Config{}, err
	}
	dataDir, err := absPath(env("DATA_DIR", "./.data"))
	if err != nil {
		return Config{}, err
	}
	catalogPath, err := absPath(env("CATALOG_PATH", filepath.Join(skillsDir, ".catalog.json")))
	if err != nil {
		return Config{}, err
	}

	port := env("PORT", "8787")
	return Config{
		Port:            port,
		PublicURL:       strings.TrimRight(env("PUBLIC_URL", "http://localhost:"+port), "/"),
		SkillsDir:       skillsDir,
		CatalogPath:     catalogPath,
		DataDir:         dataDir,
		AllowedOrigin:   env("ALLOWED_ORIGIN", "http://localhost:3000"),
		AnthropicAPIKey: os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:  env("ANTHROPIC_MODEL", "claude-sonnet-5-5"),
		GitHubToken:     os.Getenv("GITHUB_TOKEN"),
		AuthURL:         strings.TrimRight(env("AUTH_URL", ""), "/"),
		AuthAppID:       env("AUTH_APP_ID", "my-skills-directory"),
		OwnerEmails:     splitList(env("OWNER_EMAIL", "")),
		LinkSecret:      env("LINK_SECRET", ""),
	}, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func absPath(p string) (string, error) {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[2:])
	}
	return filepath.Abs(p)
}

// loadDotEnv sets KEY=VALUE pairs from the first files found, keeping existing variables.
func loadDotEnv(paths ...string) {
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(strings.TrimPrefix(key, "export "))
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			if _, exists := os.LookupEnv(key); !exists {
				os.Setenv(key, value)
			}
		}
		f.Close()
	}
}

// splitList splits a comma separated list, dropping blanks.
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
