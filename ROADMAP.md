# Roadmap

Steps 1 to 6 are implemented. Step 7 is still to do.

Development steps for `mcmon`. Each step ends with something you can run and
check. Commit after each one.

## Step 0: Project setup

- [x] Move the project out of OneDrive
- [x] `git init`
- [x] `go mod init github.com/mordecoi/mcmon`
- [x] `go get github.com/gorcon/rcon`
- [x] First commit

gorcon shows as `// indirect` in `go.mod` until something imports it. Don't run
`go mod tidy` before then, or it will remove the dependency.

## Step 1: RCON client (`internal/rcon`)

**Concepts:** packages, structs, pointer-receiver methods, returning
`(value, error)`, import aliases, what `internal/` means.

- [x] **1a.** Write `New`, `Send` and `Close`. `Send` connects the first time
  it's called. Test it with a throwaway `cmd/rcontry/main.go` that sends `list`.
- [x] **1b.** Add reconnecting. Change the throwaway main to send `list` every
  2 seconds, then restart the server while it runs. It should print errors while
  the server is down and recover on its own.
- [x] **1c.** Add a `sync.Mutex` so two commands can't use the connection at the
  same time. This can wait until step 6.

**Pitfalls:**
- Your package is named `rcon` and imports gorcon's `rcon`, so the import needs
  an alias.
- Use `SetDialTimeout` / `SetDeadline`, or a dead server can leave `Send`
  hanging.

**Done when:** `list` prints the player count and survives a server restart.

## Step 2: Log tailer (`internal/logtail`)

**Concepts:** `bufio.Reader`, `io.EOF`, goroutines, channels,
`context.Context` for stopping a goroutine.

- [x] Follow `latest.log` and send each line on a channel. A good starting shape
  is `Follow(ctx, path) (<-chan string, <-chan error)`.
- [x] At the end of the file, wait about 250ms and read again. Plain polling is
  simpler than file-change notifications and works fine here.
- [x] Handle rotation: if the file shrinks or is replaced, reopen it.
- [x] Decide whether starting the tailer shows the last N lines or only new ones.

**Pitfalls:**
- At the end of the file, `ReadString('\n')` can return a partial line together
  with `io.EOF`. Keep that piece and don't send it as a full line yet.
- Minecraft renames `latest.log` during rotation. If your open handle doesn't
  allow that, Minecraft's rename can fail. Check which share mode Go's `os.Open`
  uses on Windows. If it doesn't include `FILE_SHARE_DELETE`, open the file
  yourself with `golang.org/x/sys/windows`.

**Done when:** new lines appear live, and after a server restart the tailer
follows the new `latest.log`.

## Step 3: Metrics (`internal/metrics`)

**Concepts:** calling a third-party API and returning a plain `Snapshot` struct.

- [x] `go get github.com/shirou/gopsutil/v4`
- [x] Return CPU %, RAM used/total and disk used/total in one struct.
- [x] Throwaway main that prints a snapshot once per second.

**Pitfalls:**
- `cpu.Percent(interval, false)` waits for the whole `interval` before
  returning. Passing `0` compares against the previous call instead, so the
  first reading is meaningless.
- Pass `disk.Usage` a Windows-style path like `C:\`.

**Done when:** a loop prints CPU, RAM and disk once per second.

## Step 4: Config (`internal/config`)

Not in the original build order, but needed before step 6.

- [x] Struct with RCON address, password, log path and poll intervals.
- [x] Load it from a TOML file, with environment variables taking priority
  (e.g. `MCMON_RCON_PASSWORD`). This needs a TOML library, such as
  `github.com/BurntSushi/toml`.
- [x] Fill in `config.example.toml` with placeholders only.
- [x] Read config once in `main` and pass it down. No globals.

## Step 5: Static UI (`internal/ui`)

**Decide first:** Bubble Tea v1 or v2 (see Decisions below).

**Concepts:** `Init` / `Update` / `View`, `tea.NewProgram`, key and window-size
messages, lipgloss borders and vertical joins.

- [x] Three boxes with hardcoded text that fill the terminal.
- [x] Resize correctly on window-size messages.
- [x] Quit on `q` or `ctrl+c`.
- [x] Check it at a narrow width, since it will also be used from a phone.

## Step 6: Connect the real sources

One at a time, easiest first:

- [x] **Metrics** with `tea.Tick` (the polling pattern).
- [x] **Input and RCON.** Pressing Enter returns a `tea.Cmd` that calls `Send`,
  and the reply comes back as a message. `Update` never calls `Send` itself.
- [x] **Log tail** with a command that waits on the channel and then re-issues
  itself (the pushing pattern).
- [x] **Status line** for showing errors.

## Step 7: Run it for real on the desktop

- [ ] First test against the local vanilla server: `go test ./...`,
  `mcmon -check`, then the UI, including a restart while mcmon is open.
- [ ] Install and start the Windows OpenSSH server on the desktop.
- [ ] Build the binary and copy it to the desktop.
- [ ] SSH in over Tailscale and run it, from the laptop and from the phone.
- [ ] Make sure the Minecraft server runs as a scheduled task or service, not
  from an SSH session, or it stops when you disconnect.

Windows has no `tmux`, so mcmon runs as a foreground tool over SSH. That's fine,
because closing it doesn't affect the server.

## Decisions

- **Bubble Tea v2**, not v1. v2 is stable (v2.0.9 as of 2026-09-18), and bubbles
  and lipgloss have v2 versions too. The v2 import paths are
  `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` and
  `charm.land/lipgloss/v2`. Most tutorials are written for v1 (v1.3.10), and
  some APIs changed, including the `View` return type and key messages.
