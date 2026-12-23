# mcmon

A terminal UI to monitor and control a Minecraft server over SSH. It shows the
host's CPU, RAM and disk, follows `latest.log`, and sends commands over RCON.

## Setup

1. In the server's `server.properties`, set `enable-rcon=true` and a
   `rcon.password`, then restart the server. Don't expose the RCON port to the
   internet: RCON isn't encrypted.
2. Copy `config.example.toml` to `config.toml` and fill in the log path and the
   password. `config.toml` is git-ignored. The password can also come from the
   `MCMON_RCON_PASSWORD` environment variable, which takes priority.
3. Build it and test the connections:

   ```powershell
   go build -o mcmon.exe ./cmd/mcmon
   .\mcmon.exe -check
   ```

   `-check` reads the metrics and the log, sends `list`, prints the results and
   exits.
4. Run `.\mcmon.exe`.

Without `-config`, mcmon looks for `config.toml` in the current folder and then
next to the program. `MCMON_RCON_ADDRESS` and `MCMON_LOG_PATH` also work.

## Keys

| Key | Typing a command | Log selected |
|---|---|---|
| `Enter` | send | back to the input |
| `↑` / `↓` | command history | scroll |
| `PgUp` / `PgDn` | scroll the log | scroll the log |
| `G` / `End` | | go to the newest line |
| `Tab` | select the log | back to the input |
| `Esc` | clear the input | back to the input |
| `q` | | quit |
| `Ctrl+C` | quit | quit |

Quitting mcmon doesn't stop the server. The `stop` command does, and mcmon can't
start it again.

If the connection drops while a command is running, mcmon reports it but doesn't
resend it, because the server may already have run it.

## Tests

```powershell
go vet ./...
go test ./...
```
