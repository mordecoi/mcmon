package ui

import (
	"github.com/mordecoi/mcmon/internal/logtail"
	"github.com/mordecoi/mcmon/internal/metrics"
)

// Slow work runs inside commands and comes back to Update as one of these.

type metricsMsg struct {
	snap metrics.Snapshot
	err  error
}

// sampleMsg means it's time to take another metrics sample.
type sampleMsg struct{}

type logMsg logtail.Event

type replyMsg struct {
	reply string
	err   error
}
