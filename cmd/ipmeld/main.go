// ipmeld is a small, fast IP geolocation service that merges ip2region
// (accurate for China) with DB-IP Lite (accurate for the rest of the world)
// behind one HTTP API, with automatic database updates.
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

	"github.com/fjtraindriver/ipmeld/internal/config"
	"github.com/fjtraindriver/ipmeld/internal/geo"
	"github.com/fjtraindriver/ipmeld/internal/server"
	"github.com/fjtraindriver/ipmeld/internal/update"
)

// Version is overridden at build time with -ldflags "-X main.Version=x.y.z".
var Version = "0.1.0"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	cfg := config.Load()

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("ipmeld: create data dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, geo.BackupDir), 0o755); err != nil {
		log.Fatalf("ipmeld: create backup dir: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var srv *server.Server
	var updater *update.Updater
	if cfg.AutoUpdate {
		updater = update.New(cfg.DataDir, func() error {
			// During the first-boot download below, srv does not exist yet;
			// the engine is loaded right after, so reloading is a no-op.
			if srv == nil {
				return nil
			}
			return srv.Reload()
		})
	}

	// First boot with an empty data directory: fetch the databases before
	// serving, so a fresh deployment works out of the box.
	if !fileExists(filepath.Join(cfg.DataDir, geo.FileXDBv4)) || !fileExists(filepath.Join(cfg.DataDir, geo.FileCityDB)) {
		if updater == nil {
			log.Fatalf("ipmeld: databases not found in %s and auto update is disabled; "+
				"run scripts/download-data.sh or set IPMELD_AUTO_UPDATE=true", cfg.DataDir)
		}
		log.Printf("ipmeld: databases missing, downloading for first boot ...")
		if err := updater.Run(ctx); err != nil {
			log.Printf("ipmeld: first download incomplete: %v", err)
		}
	}

	engine, err := geo.Load(cfg.DataDir)
	if err != nil {
		log.Fatalf("ipmeld: %v", err)
	}
	srv = server.New(cfg, Version, engine, updater)

	if updater != nil {
		go updater.Loop(ctx, cfg.UpdateEvery, cfg.UpdateOnStart)
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	log.Printf("ipmeld %s listening on %s, data dir %s, auto update %v (every %s)",
		Version, cfg.Addr, cfg.DataDir, cfg.AutoUpdate, cfg.UpdateEvery)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("ipmeld: serve: %v", err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
