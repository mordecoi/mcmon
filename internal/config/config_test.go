package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, content string) string {
	t.Helper()
	for _, k := range []string{"MCMON_RCON_ADDRESS", "MCMON_RCON_PASSWORD", "MCMON_LOG_PATH"} {
		t.Setenv(k, "")
	}
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadFileAndDefaults(t *testing.T) {
	p := write(t, "[rcon]\npassword = 'pw'\n[log]\npath = 'C:\\mc\\logs\\latest.log'\n[metrics]\ninterval = '5s'\n")
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RCON.Password != "pw" || cfg.Log.Path != `C:\mc\logs\latest.log` || cfg.Metrics.Interval != 5*time.Second {
		t.Errorf("file values not applied: %+v", cfg)
	}
	if cfg.RCON.Address != "localhost:25575" || cfg.Log.History != 200 {
		t.Errorf("defaults lost: %+v", cfg)
	}
	if cfg.Metrics.Disk == "" {
		t.Error("disk was not derived")
	}
}

func TestEnvironmentWins(t *testing.T) {
	p := write(t, "[rcon]\npassword = 'file'\n[log]\npath = 'x'\n")
	t.Setenv("MCMON_RCON_PASSWORD", "env")
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RCON.Password != "env" {
		t.Errorf("password = %q, want env", cfg.RCON.Password)
	}
}

// Notepad and PowerShell 5 can save files with a byte order mark.
func TestLoadWithBOM(t *testing.T) {
	if _, err := Load(write(t, "\ufeff[log]\npath = 'x'\n")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadErrors(t *testing.T) {
	for name, tc := range map[string]struct{ content, want string }{
		"no log path":  {"", "log path"},
		"typo":         {"[log]\npaht = 'x'\n", "log.paht"},
		"missing unit": {"[log]\npath = 'x'\n[metrics]\ninterval = 2\n", "unit"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, tc.content))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestExampleConfigLoads(t *testing.T) {
	write(t, "") // clears the environment
	if _, err := Load(filepath.Join("..", "..", "config.example.toml")); err != nil {
		t.Fatal(err)
	}
}
