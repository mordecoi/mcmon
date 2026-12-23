# CLAUDE.md

## Project

`mcmon` — a terminal UI for monitoring and controlling a modded Minecraft server
running on a Windows desktop. Used over SSH from a laptop or phone on a Tailscale
network, while the desktop sits at the Windows lock screen (no GUI session).

Three panes:
- **Top:** live CPU / RAM / disk usage of the host.
- **Middle:** tail of the last N lines of `logs/latest.log`.
- **Bottom:** input box that sends commands to the server over RCON.

## Working with me

I'm learning Go and Bubble Tea. **Do not write the implementation for me.**

- Explain the concept, the API surface, and the pitfalls — then let me write it.
- If I'm stuck, give a hint or a minimal signature, not a finished function.
- Reviewing and critiquing code I've already written is always welcome.
- If I explicitly ask for a full implementation, that overrides this.

## Stack

- Go (targeting Windows as the host; the TUI itself should stay portable)
- `charm.land/bubbletea/v2` — runtime
- `charm.land/bubbles/v2` — `textinput`, `viewport`
- `charm.land/lipgloss/v2` — styling and layout
- `github.com/gorcon/rcon` — RCON client
- `github.com/shirou/gopsutil/v4` — system metrics
- `github.com/BurntSushi/toml` — config file
- `golang.org/x/sys/windows` — opens the log so Minecraft can still rotate it

## Layout

```
mcmon/
├── go.mod
├── config.example.toml
├── cmd/
│   └── mcmon/
│       └── main.go          # flags, config load, wire deps, start tea.Program
└── internal/
    ├── config/
    │   └── config.go        # RCON host/password, log path, poll intervals
    ├── rcon/
    │   └── client.go        # connect, Send(cmd) (string, error), reconnect
    ├── logtail/
    │   └── tail.go          # follow latest.log, emit lines on a channel
    ├── metrics/
    │   └── sampler.go       # CPU / RAM / disk snapshot
    └── ui/
        ├── model.go         # Model struct + Init()
        ├── update.go        # Update(): message handling
        ├── view.go          # View(): lipgloss layout of the three panes
        └── messages.go      # custom tea.Msg types
```

### Boundaries

The three domain packages (`rcon`, `logtail`, `metrics`) must **not** import
anything from `ui` or from Bubble Tea. They return plain data or push to
channels. The `ui` package adapts them into `tea.Msg` values.

This is so each one can be exercised from a throwaway `main` before the TUI
exists.

## Architecture rules

**Elm architecture.** One `Model` holds all state. `Update` takes a message and
returns a new model plus an optional `tea.Cmd`. `View` renders the model to a
string and has no side effects.

**`Update` must never block.** No network calls, no disk reads, no sleeps. All
slow work happens inside a `tea.Cmd` or a goroutine and returns as a message.

**One source of truth for rendering.** The three panes update at different rates
(metrics on a timer, log lines on arrival, input on keypress). Everything goes
through the model — no package writes to stdout directly.

**Two async patterns in use:**
- *Polling* (metrics): `tea.Tick` schedules a message; on receipt, sample and
  schedule the next tick.
- *Pushing* (log lines): tailer goroutine writes to a channel; bridge it with a
  command that blocks on the channel and re-issues itself, or hold the
  `*tea.Program` and call `p.Send()`.

## Known gotchas

- **Log rotation.** Minecraft renames `latest.log` and creates a new one. If the
  file size drops or the inode/handle changes, reopen it.
- **Windows file locking.** Open the log with shared read/write access, or the
  server's own handle will cause access-denied errors.
- **Viewport sizing.** `viewport` needs an explicit width/height. Handle
  `tea.WindowSizeMsg` and give it whatever remains after the metrics bar and the
  input line.
- **RCON drops.** The server closes the connection on restart. The client should
  detect a dead connection and reconnect rather than erroring out permanently.
- **SSH sessions.** Processes started from SSH die when the session closes. When
  running this over SSH, use `tmux`/`screen`, or accept that it's a foreground
  tool.
- **Secrets.** The RCON password comes from config or environment. Never commit
  it; `config.example.toml` holds placeholders only.

## Local test server (laptop)

Development happens on the laptop against a vanilla stand-in for the real server.

- **Location:** `C:\Users\fgome\mc-test-server` (outside the repo and OneDrive).
- **Version:** vanilla 1.21.11. The laptop has Java 24, and 26.x needs Java 25,
  so don't upgrade it without installing a newer JDK.
- **RCON:** `localhost:25575`. The password is only in that folder's
  `server.properties` (`rcon.password`). Load it into the environment:
  ```powershell
  $env:MCMON_RCON_PASSWORD = (Select-String C:\Users\fgome\mc-test-server\server.properties -Pattern '^rcon\.password=(.*)').Matches[0].Groups[1].Value
  ```
- **Log:** `C:\Users\fgome\mc-test-server\logs\latest.log`.
- **Start / stop:** start with `start.bat` in that folder. Stop with `stop` in its
  console or over RCON. Don't kill the process.
- **Testing rotation:** restarting the server (or passing midnight) compresses
  `latest.log` to `YYYY-MM-DD-N.log.gz` and starts a new `latest.log`.
- **Differences from production:** production is modded and runs on the desktop,
  so its log has extra mod-loader lines. RCON behaves the same way.

## Build order

1. `rcon` package + throwaway main that runs `list` and prints the result.
2. `logtail` printing lines to stdout, including rotation handling.
3. `metrics` printing one snapshot.
4. UI with a static three-box layout and hardcoded strings.
5. Wire the real sources in one at a time.

Detailed steps, pitfalls and progress checkboxes are in `ROADMAP.md`.

## Conventions

- Errors bubble up; the UI shows them in a status line rather than panicking.
- Config is read once at startup and passed down — no globals.
- Keep `View` cheap; it runs on every message.
