// Command server runs the skills directory API.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/config"
	"github.com/oscarprdev/my-skills-directory/backend/internal/httpapi"
	"github.com/oscarprdev/my-skills-directory/backend/internal/install"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := catalog.Open(cfg.CatalogPath)
	if err != nil {
		log.Fatalf("open catalog: %v", err)
	}

	router := httpapi.NewRouter(httpapi.Deps{
		Skills:        skills.NewRepository(cfg.SkillsDir),
		Catalog:       store,
		Installer:     install.New(cfg.PublicURL),
		AllowedOrigin: cfg.AllowedOrigin,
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
