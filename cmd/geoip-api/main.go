package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"geoip-api/internal/cache"
	"geoip-api/internal/config"
	"geoip-api/internal/geoip"
	"geoip-api/internal/httpapi"
	"geoip-api/internal/updater"
	"github.com/joho/godotenv"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			os.Exit(1)
		}
		return
	}
	startedAt := time.Now().UTC()
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		panic(err)
	}
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel(cfg.LogLevel)}))
	manager := geoip.New()
	for _, item := range []struct {
		kind geoip.Kind
		path string
	}{{geoip.KindASN, cfg.DatabasePath("asn")}, {geoip.KindCity, cfg.DatabasePath("city")}, {geoip.KindCountry, cfg.DatabasePath("country")}} {
		log.Info("loading geoip database", "database", item.kind, "path", item.path)
		if geoip.FileExists(item.path) {
			if err := manager.Load(item.kind, item.path); err != nil {
				log.Error("geoip database load failed", "database", item.kind, "path", item.path, "error", err)
			} else {
				log.Info("geoip database loaded", "database", item.kind, "path", item.path)
			}
		} else {
			log.Warn("geoip database file not found", "database", item.kind, "path", item.path)
		}
	}
	var c *cache.Cache
	if cfg.CacheEnabled {
		c = cache.New(cfg.CacheMaxEntries, cfg.CacheTTL)
	} else {
		c = cache.New(1, time.Second)
	}
	api := httpapi.New(manager, c, cfg.CacheEnabled, log, startedAt)
	if err := api.OpenCatalog(); err != nil {
		log.Error("open catalog failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := api.CloseCatalog(); err != nil {
			log.Error("close catalog failed", "error", err)
		}
	}()
	update := updater.New(cfg, manager, log)
	configuredDatabases := make([]string, 0, 3)
	if cfg.MaxMindASNURL != "" {
		configuredDatabases = append(configuredDatabases, string(geoip.KindASN))
	}
	if cfg.MaxMindCityURL != "" {
		configuredDatabases = append(configuredDatabases, string(geoip.KindCity))
	}
	if cfg.MaxMindCountryURL != "" {
		configuredDatabases = append(configuredDatabases, string(geoip.KindCountry))
	}
	log.Info("geoip database update schedule",
		"enabled", cfg.AutoUpdate,
		"cron", cfg.UpdateInterval,
		"databases", configuredDatabases,
	)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := update.Start(ctx); err != nil {
		log.Error("start updater failed", "error", err)
	}
	server := &http.Server{Addr: cfg.Host + ":" + strconv.Itoa(cfg.Port), Handler: api.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info("http server started", "address", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server stopped", "error", err)
			stop()
		}
	}()
	<-ctx.Done()
	update.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("http server shutdown failed", "error", err)
	}
	manager.Close()
}

func healthcheck() error {
	// The scratch image has no shell or curl, so the binary performs its own probe.
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:3000/healthz")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errors.New("healthz returned " + resp.Status)
	}
	return nil
}

func logLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
