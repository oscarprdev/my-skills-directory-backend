// Command server runs the skills directory API.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/agent"
	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/config"
	"github.com/oscarprdev/my-skills-directory/backend/internal/httpapi"
	"github.com/oscarprdev/my-skills-directory/backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory/backend/internal/install"
	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
	"github.com/oscarprdev/my-skills-directory/backend/internal/llm/anthropic"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory/backend/internal/webfetch"
)

// newProvider picks the LLM strategy from config. Add other providers here.
func newProvider(cfg config.Config) llm.Provider {
	if cfg.AnthropicAPIKey == "" {
		log.Print("ANTHROPIC_API_KEY is not set: the skill creator is disabled")
		return llm.Disabled{}
	}
	return anthropic.New(cfg.AnthropicAPIKey, cfg.AnthropicModel)
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := catalog.Open(cfg.CatalogPath)
	if err != nil {
		log.Fatalf("open catalog: %v", err)
	}

	repo := skills.NewRepository(cfg.SkillsDir)
	provider := newProvider(cfg)
	creator := agent.New(provider, agent.NewLibrary(repo, store), webfetch.NewHTTPFetcher())

	router := httpapi.NewRouter(httpapi.Deps{
		Skills:          repo,
		Catalog:         store,
		Installer:       install.New(cfg.PublicURL),
		Importer:        importer.NewGitHubSource(cfg.GitHubToken),
		AllowedOrigin:   cfg.AllowedOrigin,
		Creator:         creator,
		Sessions:        agent.NewSessions(filepath.Join(cfg.DataDir, "drafts")),
		CreatorEnabled:  cfg.AnthropicAPIKey != "",
		CreatorProvider: provider.Name(),
	})

	// No WriteTimeout: the creator streams agent progress for as long as a turn runs.
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("skills API on :%s (skills: %s)", cfg.Port, cfg.SkillsDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}
