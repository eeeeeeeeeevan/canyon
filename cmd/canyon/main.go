// Command canyon runs a canyon server: fault tolerant in-memory key/value
// caching for fast storage and retrieval.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"canyon/server"
)

func main() {
	configPath := defaultPath(os.UserConfigDir, ".config", "config.toml")
	dbPath := defaultPath(dataDir, ".local/share", "db.canyon")

	flag.StringVar(&configPath, "config", configPath, "path to config.toml")
	flag.StringVar(&configPath, "c", configPath, "path to config.toml (shorthand)")
	flag.StringVar(&dbPath, "database", dbPath, "path to db.canyon")
	flag.StringVar(&dbPath, "d", dbPath, "path to db.canyon (shorthand)")
	flag.Usage = usage
	flag.Parse()

	setupLogging()

	slog.Info("loading config", "path", configPath)
	config, err := server.LoadConfig(configPath)
	if err != nil {
		fatal("failed to load config", err)
	}

	slog.Info("loading database", "path", dbPath)
	db, err := server.OpenDB(dbPath)
	if err != nil {
		fatal("failed to load database", err)
	}

	srv := server.New(config, db)

	done := make(chan struct{})
	defer close(done)
	go srv.Autosave(time.Duration(config.AutosaveInterval)*time.Second, done)

	go func() {
		if err := srv.Listen(); err != nil {
			fatal("listener failed", err)
		}
	}()

	// save on the way out
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	slog.Info("shutting down", "signal", <-signals)

	if err := db.Save(); err != nil {
		fatal("failed to save database", err)
	}
	if err := db.Close(); err != nil {
		fatal("failed to close database", err)
	}
}

func usage() {
	fmt.Fprint(flag.CommandLine.Output(), `Usage: canyon [OPTIONS]...
Canyon - fault tolerant in-memory key value cache.

  -h, --help       display this help and exit
  -c, --config     specify config.toml path
  -d, --database   specify db.canyon path
`)
}

// set CANYON_LOG for more verbose logging
func setupLogging() {
	var level slog.Level
	if err := level.UnmarshalText([]byte(os.Getenv("CANYON_LOG"))); err != nil {
		level = slog.LevelInfo
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
}

// cwd/relpath
func defaultPath(dir func() (string, error), fallback, name string) string {
	base, err := dir()
	if err != nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return name
		}
		base = filepath.Join(home, fallback)
	}
	return filepath.Join(base, "canyon", name)
}

// XDG data directory
func dataDir() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local/share"), nil
}

func fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}
