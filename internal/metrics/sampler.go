// Package metrics reads the host's CPU, memory and disk usage.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// Snapshot is the host's usage at one moment. Sizes are in bytes.
type Snapshot struct {
	CPUPercent float64
	Memory     Usage
	Disk       Usage
}

type Usage struct {
	Used, Total uint64
}

// Percent returns 0 when the total is unknown.
func (u Usage) Percent() float64 {
	if u.Total == 0 {
		return 0
	}
	return float64(u.Used) / float64(u.Total) * 100
}

// Sampler takes snapshots. Don't call Sample from two goroutines at once.
type Sampler struct {
	diskPath string
	primed   bool
}

func New(diskPath string) *Sampler {
	return &Sampler{diskPath: diskPath}
}

// Sample returns whatever could be read, along with any errors. The first call
// takes a moment: CPU usage is a difference between two readings, and there is
// no earlier one to compare with yet.
func (s *Sampler) Sample(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	var errs []error

	interval := time.Duration(0) // compare with the previous call
	if !s.primed {
		interval = 250 * time.Millisecond
	}
	if p, err := cpu.PercentWithContext(ctx, interval, false); err != nil {
		errs = append(errs, fmt.Errorf("reading CPU: %w", err))
	} else if len(p) > 0 {
		snap.CPUPercent = p[0]
		s.primed = true
	}

	if m, err := mem.VirtualMemoryWithContext(ctx); err != nil {
		errs = append(errs, fmt.Errorf("reading memory: %w", err))
	} else {
		snap.Memory = Usage{Used: m.Used, Total: m.Total}
	}

	if d, err := disk.UsageWithContext(ctx, s.diskPath); err != nil {
		errs = append(errs, fmt.Errorf("reading disk %s: %w", s.diskPath, err))
	} else {
		snap.Disk = Usage{Used: d.Used, Total: d.Total}
	}
	return snap, errors.Join(errs...)
}
