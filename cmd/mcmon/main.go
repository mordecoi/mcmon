// Command mcmon monitors and controls a Minecraft server from the terminal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mordecoi/mcmon/internal/config"
	"github.com/mordecoi/mcmon/internal/logtail"
	"github.com/mordecoi/mcmon/internal/metrics"
	"github.com/mordecoi/mcmon/internal/rcon"
	"github.com/mordecoi/mcmon/internal/ui"
)

func main() {
	path := flag.String("config", "", "config file (default: config.toml here, or next to the program)")
	check := flag.Bool("check", false, "test the metrics, the log and RCON, print the results and exit")
	flag.Parse()

	if err := run(*path, *check); err != nil {
		fmt.Fprintln(os.Stderr, "mcmon:", err)
		os.Exit(1)
	}
}

func run(path string, check bool) error {
	if path == "" {
		path = findConfig()
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	client := rcon.New(cfg.RCON.Address, cfg.RCON.Password, cfg.RCON.Timeout)
	sampler := metrics.New(cfg.Metrics.Disk)
	if check {
		defer client.Close()
		return runCheck(os.Stdout, cfg, client, sampler)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = tea.NewProgram(ui.New(ui.Deps{
		RCON:            client,
		Metrics:         sampler,
		Log:             logtail.Follow(ctx, cfg.Log.Path, logtail.Options{History: cfg.Log.History, Poll: cfg.Log.PollInterval}),
		MetricsInterval: cfg.Metrics.Interval,
		DiskName:        cfg.Metrics.Disk,
	})).Run()
	// The connection isn't closed here: a command could still be waiting for a
	// reply and would delay quitting. The system closes it on exit.
	return err
}

// findConfig returns the first config.toml that exists, or "" to rely on the
// environment alone. SSH sessions start in the home folder, so it also looks
// next to the program.
func findConfig() string {
	candidates := []string{"config.toml"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "config.toml"))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// runCheck tries each source once, without the interface. The only command it
// sends is "list".
func runCheck(w io.Writer, cfg config.Config, client *rcon.Client, sampler *metrics.Sampler) error {
	failed := false
	report := func(name, ok string, err error) {
		if err != nil {
			failed = true
			fmt.Fprintf(w, "FAIL  %-8s %v\n", name, err)
			return
		}
		fmt.Fprintf(w, "ok    %-8s %s\n", name, ok)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snap, err := sampler.Sample(ctx)
	report("metrics", fmt.Sprintf("CPU %.0f%%, RAM %.0f%%, disk %s %.0f%%",
		snap.CPUPercent, snap.Memory.Percent(), cfg.Metrics.Disk, snap.Disk.Percent()), err)

	event, open := <-logtail.Follow(ctx, cfg.Log.Path, logtail.Options{History: 1, Poll: cfg.Log.PollInterval})
	if !open {
		event.Err = ctx.Err()
	}
	last := "(empty)"
	if n := len(event.Lines); n > 0 {
		last = fmt.Sprintf("last line: %q", event.Lines[n-1])
	}
	report("log", last, event.Err)

	reply, err := client.Send("list")
	report("rcon", fmt.Sprintf("%q", reply), err)

	if failed {
		return errors.New("some checks failed")
	}
	return nil
}
