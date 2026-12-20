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

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/config"
	"github.com/oscarprdev/my-skills-directory-backend/internal/httpapi"
	"github.com/oscarprdev/my-skills-directory-backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	owner, err := workspace.Open(cfg.SkillsDir, cfg.CatalogPath, cfg.PublicURL)
	if err != nil {
		log.Fatalf("open skills: %v", err)
	}

	// Without an Auth Manager everyone shares the owner's workspace (local development).
	// With one, only the owner sees it and every other user starts with an empty workspace.
	var verifier auth.Verifier = auth.Open{}
	var workspaces workspace.Resolver = workspace.NewSingle(owner)
	if cfg.AuthURL != "" {
		verifier = auth.NewManager(cfg.AuthURL, cfg.AuthAppID, nil)
		workspaces = workspace.NewPerUser(owner, cfg.OwnerEmails, filepath.Join(cfg.DataDir, "users"), cfg.PublicURL)
		if len(cfg.OwnerEmails) == 0 {
			log.Printf("OWNER_EMAIL is empty: every user gets a private, empty workspace and nobody sees %s", cfg.SkillsDir)
		}
	} else {
		log.Printf("AUTH_URL is empty: no sign-in, everyone shares %s", cfg.SkillsDir)
	}

	router := httpapi.NewRouter(httpapi.Deps{
		Workspaces:    workspaces,
		Auth:          verifier,
		Importer:      importer.NewGitHubSource(cfg.GitHubToken),
		AllowedOrigin: cfg.AllowedOrigin,
	})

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
