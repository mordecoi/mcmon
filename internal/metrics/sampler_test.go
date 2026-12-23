package metrics

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSampleThisMachine(t *testing.T) {
	s := New(t.TempDir())
	for range 2 {
		snap, err := s.Sample(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if snap.CPUPercent < 0 || snap.CPUPercent > 100 {
			t.Errorf("CPU = %v", snap.CPUPercent)
		}
		for name, u := range map[string]Usage{"memory": snap.Memory, "disk": snap.Disk} {
			if u.Total == 0 || u.Used > u.Total {
				t.Errorf("%s = %+v", name, u)
			}
		}
	}
}

func TestBadDiskKeepsTheRest(t *testing.T) {
	snap, err := New(filepath.Join(t.TempDir(), "nope")).Sample(context.Background())
	if err == nil {
		t.Error("expected an error for a missing disk path")
	}
	if snap.Memory.Total == 0 {
		t.Error("memory should still be reported")
	}
}
