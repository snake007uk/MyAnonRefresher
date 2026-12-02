# MyAnonRefresher

Keeps your MyAnonamouse (MAM) dynamic seedbox IP up to date. It runs once and exits, so you run it from cron.

Each run:

1. Reads the settings, then the state file.
2. Asks MAM (`jsonIp.php`) and ipinfo.io for your public IP and ASN. If they differ, it logs a **WARNING** and uses MAM's answer.
3. Sends the update to MAM (`dynamicSeedbox.php`) with your `mam_id` cookie. This happens on every run, even if the IP hasn't changed, so the cookie is checked every time.
4. If MAM sends back a new `mam_id`, it saves it to the state file, logs that the cookie has changed (first 8 characters of the old and new cookie only) and uses it from then on.
5. Logs any IP or ASN change as `IP old → new, ASN old → new`.
6. Saves the state file and exits with `0` if MAM accepted the update, or `1` otherwise.

## Requirements

- Go 1.27 or newer to build it
- cron, or anything else that can run a program on a schedule
- Internet access to `t.myanonamouse.net` and `ipinfo.io`

## Settings

Each setting is taken from the first of these that is set: command-line flag, environment variable, `config.yaml`, default.

| Setting | Flag | Environment variable | `config.yaml` key | Default |
|---|---|---|---|---|
| Config file | `-config` | `MAR_CONFIG_FILE` | – | `/config/config.yaml` |
| State file | `-state-file` | `MAR_STATE_FILE` | `state_file` | `/config/myanonrefresher-state.json` |
| Log file | `-log-file` | `MAR_LOG_FILE` | `log_file` | `/tmp/app.log` |
| Log level (`debug`, `info`, `warn`, `error`) | `-log-level` | `MAR_LOG_LEVEL` | `log_level` | `info` |
| Timeout per HTTP request | `-timeout` | `MAR_TIMEOUT` | `timeout` | `10s` |
| MAM cookie (required) | – | `MAM_ID_FILE` (path to a file holding it), then `MAM_ID` | `mam_id` | – |
| ipinfo.io token (optional) | – | `IPINFO_TOKEN` | `ipinfo_token` | – |

- The `mam_id` has no flag, so it never shows in `ps` output. The run fails if it is empty.
- A missing config file is fine at the default path, but it is an error if you name it with `-config` or `MAR_CONFIG_FILE`.
- Unknown keys in `config.yaml` are an error, which catches typos.
- Run `myanonrefresher -h` to list the flags.
- Without an ipinfo.io token, lookups share ipinfo.io's anonymous limit with everyone on your IP, so on a VPN you will often get HTTP 429. Get a free token at ipinfo.io and set `ipinfo_token` in `config.yaml` (or `IPINFO_TOKEN` in the environment).

Example `config.yaml`:

```yaml
mam_id: "your_mam_id"
# Optional (defaults shown):
# state_file: /config/myanonrefresher-state.json
# log_file: /tmp/app.log
# log_level: info
# timeout: 10s
# ipinfo_token: "your_token"
```

Keep `config.yaml` private: `chmod 600 /config/config.yaml`.

## State file

The state file is JSON, written to a temp file and then renamed so it is never left half-written, with permissions `0600`. It holds:

- the IP and ASN MAM last saw, and the IP and ASN ipinfo.io last saw (cleared when the ipinfo.io lookup fails)
- the time of the last run and of the last successful update
- the last result: HTTP status, MAM's message, and any error
- `mam_id`: the latest cookie MAM rotated to, which changes on most runs
- `configured_mam_id_sha256`: a SHA-256 hash of the `mam_id` in your config

The program never writes to `config.yaml`, so the `mam_id` there stays as you pasted it, and `configured_mam_id_sha256` changes only when you edit it. If you change the `mam_id` in your config, the program sees that the hash no longer matches and uses your new value instead of the saved one.

By default the state file sits next to `config.yaml` in `/config`, so the latest `mam_id` survives a reboot. The program must be able to write to `/config`. Don't put the state file in `/tmp`, which is often cleared on reboot. If the state file is lost, the program goes back to the `mam_id` in your config, which MAM may have already replaced.

A corrupt state file stops the run with an error rather than being overwritten. Fix or delete it.

The old `/tmp/networkip` hash file is no longer used, so you can delete it.

## What gets logged

Logs go to the console and to the log file. The log file rotates at 5 MB, keeps 2 compressed backups and drops them after 7 days.

| Situation | Level |
|---|---|
| MAM accepted the update (HTTP 200) | INFO |
| MAM throttled the update (HTTP 429, e.g. "Last Change too recent"); retried on the next run | WARN |
| MAM rejected the update (HTTP 403, e.g. invalid cookie or wrong session type) | ERROR |
| MAM redirected the request, which usually means the cookie is invalid or expired (redirects are not followed) | ERROR |
| MAM and ipinfo.io report different IPs or ASNs | WARN |
| ipinfo.io rate-limited the lookup (HTTP 429, common on shared VPN IPs); the run carries on with MAM's IP. Set `ipinfo_token` (free at ipinfo.io) to raise the limit | WARN |
| MAM rotated the cookie (`The mam_id cookie has changed: MAM replaced Ab12Cd34… with Ef56Gh78…`, first 8 characters only) | INFO |
| IP or ASN changed | INFO |
| A request failed and is being retried | WARN |

Every request:

- has a timeout
- sends the User-Agent `MyAnonRefresher/<version>`
- is tried up to 3 times if it fails with a network error, bad JSON, HTTP 408 or 5xx

A 403, 429 or redirect is not retried within the same run.

## Building

```bash
go build -o myanonrefresher .
```

For Alpine or any other Linux server, build a static binary. Set `GOARCH` to match the server (`amd64`, `arm64`, …):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=$(git describe --always --dirty)" \
  -o myanonrefresher .
```

You can also run it without building: `go run .`

## Scheduling with Alpine's `/etc/periodic/15min`

Alpine's root crontab already runs everything in `/etc/periodic/15min` every 15 minutes:

```
*/15    *       *       *       *       run-parts /etc/periodic/15min
```

1. Install the binary:

    ```bash
    install -m 755 myanonrefresher /usr/local/bin/myanonrefresher
    ```

2. Add a wrapper script. `run-parts` skips files with a dot in their name, so don't add `.sh`:

    ```bash
    cat > /etc/periodic/15min/myanonrefresher <<'SCRIPT'
    #!/bin/sh
    # Settings for cron runs. Cron doesn't load your shell's environment.
    # export MAM_ID_FILE=/config/mam_id
    # export MAR_STATE_FILE=/config/myanonrefresher-state.json
    exec /usr/local/bin/myanonrefresher -config /config/config.yaml
    SCRIPT
    chmod 755 /etc/periodic/15min/myanonrefresher
    ```

3. Check that it works:

    ```bash
    run-parts --test /etc/periodic/15min      # should list myanonrefresher
    /etc/periodic/15min/myanonrefresher; echo "exit=$?"
    ```

Because MAM is contacted every 15 minutes, a failed update (for example a 429) is retried on the next run.

On other systems, add a crontab line instead, for example `*/15 * * * * /usr/local/bin/myanonrefresher` (every 15 minutes).

## Development

```bash
go vet ./...
go test -race ./...
```

The tests use fake MAM and ipinfo.io servers (`net/http/httptest`). They cover cookie rotation, 403, 429 and redirect replies, retries, IP mismatches, the state file and settings precedence.

Layout:

| Path | Purpose |
|---|---|
| `main.go` | Entry point and exit codes |
| `internal/app` | One run: IP checks, MAM update, logging, state |
| `internal/config` | Flags, environment variables, `config.yaml` |
| `internal/mam` | MAM `jsonIp.php` and `dynamicSeedbox.php` |
| `internal/ipinfo` | ipinfo.io lookup |
| `internal/httpx` | Shared HTTP client, retries, status checks |
| `internal/state` | State file read and atomic write |
| `internal/logging` | Console and rotating file logger |
