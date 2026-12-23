// Package config loads mcmon's settings from a TOML file and the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Config holds every setting. It is read once in main and passed down.
type Config struct {
	RCON    RCON    `toml:"rcon"`
	Log     Log     `toml:"log"`
	Metrics Metrics `toml:"metrics"`
}

type RCON struct {
	Address  string        `toml:"address"`
	Password string        `toml:"password"`
	Timeout  time.Duration `toml:"timeout"`
}

type Log struct {
	Path string `toml:"path"`
	// History is how many existing lines to show at startup.
	History      int           `toml:"history"`
	PollInterval time.Duration `toml:"poll_interval"`
}

type Metrics struct {
	Interval time.Duration `toml:"interval"`
	// Disk is a path on the disk to report. Empty means the log's disk.
	Disk string `toml:"disk"`
}

// Default returns the settings used for anything the file leaves out.
func Default() Config {
	return Config{
		RCON:    RCON{Address: "localhost:25575", Timeout: 5 * time.Second},
		Log:     Log{History: 200, PollInterval: 250 * time.Millisecond},
		Metrics: Metrics{Interval: 2 * time.Second},
	}
}

// Load reads path (skipped when empty), then applies environment variables,
// which take priority.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		md, err := toml.DecodeFile(path, &cfg)
		if err != nil {
			return Config{}, fmt.Errorf("reading config %s: %w", path, err)
		}
		// A misspelled key would otherwise be ignored silently.
		if extra := md.Undecoded(); len(extra) > 0 {
			return Config{}, fmt.Errorf("config %s: unknown setting %q", path, extra[0].String())
		}
	}

	for name, field := range map[string]*string{
		"MCMON_RCON_ADDRESS":  &cfg.RCON.Address,
		"MCMON_RCON_PASSWORD": &cfg.RCON.Password,
		"MCMON_LOG_PATH":      &cfg.Log.Path,
	} {
		if v := os.Getenv(name); v != "" {
			*field = v
		}
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	if cfg.Metrics.Disk == "" {
		cfg.Metrics.Disk = diskOf(cfg.Log.Path)
	}
	return cfg, nil
}

func (c Config) validate() error {
	switch {
	case strings.TrimSpace(c.Log.Path) == "":
		return errors.New("no log path: set log.path in the config file or MCMON_LOG_PATH")
	case c.RCON.Address == "":
		return errors.New("rcon.address is empty")
	case c.Log.History < 0:
		return errors.New("log.history can't be negative")
	}
	// Zero or tiny intervals would spin the CPU. They usually mean a value was
	// written without a unit: 2 is two nanoseconds, "2s" is two seconds.
	for name, d := range map[string]time.Duration{
		"rcon.timeout":      c.RCON.Timeout,
		"log.poll_interval": c.Log.PollInterval,
		"metrics.interval":  c.Metrics.Interval,
	} {
		if d < 10*time.Millisecond {
			return fmt.Errorf(`%s is too short (%s): write it with a unit, like "2s" or "250ms"`, name, d)
		}
	}
	return nil
}

// diskOf returns the root of the disk that holds path.
func diskOf(path string) string {
	if runtime.GOOS != "windows" {
		return "/"
	}
	if abs, err := filepath.Abs(path); err == nil {
		if vol := filepath.VolumeName(abs); vol != "" {
			return vol + `\`
		}
	}
	return `C:\`
}
