# Simplex semantics (S0 contract)

This is the prose contract for `simplex.probe/v0`, `simplex.config/v0` and `simplex.overlay/v0`. The Go vocabulary lives in `internal/contract`; the schemas live in `schema/`. When the three disagree, a test fails. Anything marked **provisional** is not frozen at S0.

## 1. Principles

- Simplex reports what it can observe directly. It never reads alert state, and it never checks disk.
- `check` is stateless. No hold timers, no memory between runs.
- `result` is the observation. `severity` is the judgment. They are separate fields and never substitute for each other.
- `hosts[].severity` and `overall` are **derived** from checks. They are never assigned on their own.
- Public config, fixtures, docs and labels carry host slugs only. Addresses live in the private overlay.

## 2. Check kinds

The enum is open: adding a kind is a minor change. A check instance is identified by (host slug, kind, target). `target` is an opaque string in the document; its form is fixed per kind below and never contains an address.

| Kind | Probe | Default port | Target form |
| --- | --- | --- | --- |
| `ts_reach` | TCP connect over the tailnet | 9100 | `:<port>` |
| `node_exporter` | `GET /metrics` over the tailnet | 9100 | `:<port>/metrics` |
| `prom_up` | `GET <path>` on a Prometheus | 9090 | `:<port><path>` |
| `kube_apiserver` | TCP connect over the tailnet | 6443 | `:<port>` |
| `lan_reach` (provisional) | TCP connect over the LAN address | 22 | `:<port>` |
| `ssh` (provisional) | TCP connect over the tailnet, then read the banner | 22 | `:<port>` |

- `expected` (`light` or `dark`) is **required on every check**, in config and in the document. There is no per-kind default.
- Port 18080 is never dialed. Config load rejects any check that names it, and the dialer refuses it too.
- `path` is legal only on `prom_up`, in config and in overlay overrides. A `path` on any other kind is a config error (exit `3`).
- `prom_up` path comes from an allowlist: `/metrics`, `/-/ready`, `/-/healthy`; default `/-/ready`. HTTP only, host must be an overlay slug, no userinfo, no query, no redirects, 1 MiB body cap.
- `kube_apiserver` is a TCP connect to `:6443` and nothing more: no TLS handshake, no HTTP request, no credentials. Another project owns TLS and everything above the connect, so a closed or filtered port is the only thing this kind can report.
- `lan_reach` and `ssh` land in the third S1 slice. Their rows are intent. The kind names are frozen. `ssh` dials the tailnet address only; the LAN path is the `lan_reach` kind, so one host never carries two checks with the same (kind, target). A `via` field for `ssh` would be a later minor addition.

## 3. Result classification

`down` is a definitive negative. `unknown` is indeterminate: a timeout, an unreachable network, or a DNS failure. A timeout never serializes as `down`.

| Kind | `up` | `down` | `unknown` |
| --- | --- | --- | --- |
| `ts_reach`, `lan_reach` | connect accepted; connect refused (the host answered, so the path is alive) | none | timeout, unreachable, DNS error |
| `node_exporter` | HTTP 200 | connect refused; HTTP 404 or 5xx | timeout, unreachable, DNS error |
| `kube_apiserver` | connect accepted | connect refused | timeout, unreachable, DNS error |
| `prom_up` | 200; 503 on `/-/ready`; 401 or 403; 200 on `/metrics` without `prometheus_build_info` in the first 64 KiB | connect refused; HTTP 404 or 5xx | timeout, unreachable, DNS error |
| `ssh` (provisional) | banner starts with `SSH-` (outcome `tcp_connect_ok`) | connect refused (`tcp_connect_refused`); a banner that does not start with `SSH-`, no outcome code | connect timeout (`tcp_connect_timeout`); connected but no banner within the probe budget, no outcome code; unreachable; DNS error |

HTTP statuses: for `node_exporter` only 200 is up. For `prom_up`, the up statuses are the ones in the table; `prom_auth` and the readiness 503 (`prom_not_ready`) are `prom_up` codes and apply nowhere else. Any other HTTP status is `down` with `http_unexpected_status`. That includes 401 and 403 on `node_exporter`, 503 on `node_exporter` or on any `prom_up` path other than `/-/ready`, and 3xx on every kind, because redirects are not followed.

Retry: one retry after 250 ms, on timeout only. Never retry a refusal.

## 4. Reason codes

Exactly 21 codes, closed and snake_case: the 16 frozen at S0 and the five enrichment codes added at S3. Add a code is a minor change; remove or rename is breaking. `watchdog_only`, `probe_timeout` and `peer_prometheus_*` are not Simplex codes.

An **outcome** code says what the probe saw. A **verdict** code says why the severity is what it is. Outcome codes are informational: they appear alongside a verdict code and never replace one. A check carries at most one outcome code. A healthy HTTP check (200, no body problem) carries none, and a failure with no transport detail (unreachable, DNS error) carries none. Under a blind vantage a check carries only `vantage_blind`. An **enrichment** code (section 15) says what the local tailnet daemon knows about the peer of a `ts_reach` check; it is a separate class, never replaces or counts as an outcome code, and never changes a result or a severity. `checks[].reasons[]` is sorted bytewise ascending and has no duplicates. `hosts[].reasons[]` is not re-sorted: it follows the order in section 6.

| Code | Class | Emitted when |
| --- | --- | --- |
| `tcp_connect_ok` | outcome | TCP connect accepted |
| `tcp_connect_refused` | outcome | TCP connect refused |
| `tcp_connect_timeout` | outcome | TCP connect timed out |
| `http_timeout` | outcome | connected, response timed out |
| `http_unexpected_status` | outcome | HTTP 404 or 5xx |
| `prom_not_ready` | outcome | 503 on `/-/ready` |
| `prom_auth` | outcome | HTTP 401 or 403 |
| `metrics_body_unexpected` | outcome | 200 on `/metrics` without `prometheus_build_info` in the first 64 KiB |
| `expected_dark` | verdict | check is expected dark and is not up |
| `unexpected_light` | verdict | check is expected dark and is up |
| `unexpected_dark` | verdict | check is expected light and is down |
| `held` | verdict | an unexpired hold matches |
| `probe_unknown` | verdict | check is expected light and result is `unknown` |
| `prom_pair_down` | verdict | every non-held `prom_up` check is not up (two or more) |
| `prom_pair_degraded` | verdict | some, not all, non-held `prom_up` checks are not up |
| `vantage_blind` | blind | the vantage cannot see the mesh |
| `ts_peer_online` | enrichment | the local tailnet daemon reports the peer online |
| `ts_peer_offline` | enrichment | the daemon reports the peer offline |
| `ts_peer_unmatched` | enrichment | the daemon's peer list has no entry for this host's address |
| `ts_path_direct` | enrichment | traffic to the peer goes direct |
| `ts_path_relayed` | enrichment | traffic to the peer goes through a relay |

## 5. Severity rules

Evaluated per check, in this order. The first rule that matches decides the severity; outcome codes from the probe are always kept.

1. **Blind vantage:** result `unknown`, severity RED, reasons `[vantage_blind]`. Terminal: it ends evaluation for the check, overrides holds and expected-dark, and the pair pass (rule 5) is skipped under a blind vantage. A blind check carries only `vantage_blind`.
2. **Held** (an unexpired hold matches host and kind): severity GREEN, reasons gain `held`, whatever the result. The check still runs and reports its real result. A hold is live only while its `until` is strictly after the run clock (`--now`, or the system clock); `until` at or before the clock is expired, the hold is ignored, and `validate` warns.
3. **Expected dark:** not up gives GREEN `expected_dark`. Up gives YELLOW `unexpected_light`. The prom status map does not apply here.
4. **Expected light:**
   - up: GREEN. The outcome codes `prom_not_ready`, `prom_auth` and `metrics_body_unexpected` raise it to YELLOW; they refine the `up` and add no verdict code.
   - down: YELLOW `unexpected_dark`.
   - unknown: YELLOW `probe_unknown`. Never RED on its own.
5. **Prometheus pair**, after rules 1 to 4 and never under a blind vantage, over the non-held, expected-light `prom_up` checks. With fewer than two such checks the rule is off. If none is up, each of them becomes RED and gains `prom_pair_down`. If at least one is up and at least one is not, each not-up check becomes YELLOW and gains `prom_pair_degraded`. The pair code is added to the check's other reasons, not substituted. Severity lands on `checks[]` and flows up by derivation (section 6).

An unexpected `node_exporter` that is not up is YELLOW, never RED on its own. A held `prom_up` check is outside the pair, so held plus down never fires the pair rule.

### Combination rows

Pinned so the order cannot be guessed. First matching rule of the list above; pair pass not shown.

| Expected | Result | Outcome code | Verdict | Severity |
| --- | --- | --- | --- | --- |
| dark | up | none (200) | `unexpected_light` | YELLOW |
| dark | up | `prom_not_ready` (503 on `/-/ready` counts as up) | `unexpected_light` | YELLOW |
| dark | up | `prom_auth` | `unexpected_light` | YELLOW |
| dark | not up | `http_timeout` | `expected_dark` | GREEN |
| light | up | `tcp_connect_refused` (a `ts_reach` refusal is up) | none | GREEN |
| light | up | `metrics_body_unexpected` | none | YELLOW |
| light | down | `http_unexpected_status` | `unexpected_dark` | YELLOW |
| light | unknown | `tcp_connect_timeout` | `probe_unknown` | YELLOW |
| any | unknown | none (`vantage_blind` alone) | `vantage_blind` | RED |
| any | any | any | `held` (vantage not blind) | GREEN |

## 6. Derivation

- `hosts[].severity` is the worst severity among that host's checks.
- `hosts[].reasons` is the union of `reasons[]` from the host's worst-severity checks, taken in (kind, target) order, first occurrence kept, so a GREEN host lists the reasons of all its checks.
- `overall` is the worst host severity.
- Config requires at least one host and at least one check on every host, and the probe schema requires `hosts` to have at least one entry, so `overall` is always derived from something observed and is never vacuous.
- Held and expected-dark checks are GREEN, so they never raise any rollup.
- **Blind:** every check and host is RED, so `overall` is RED by plain derivation. The only special case is the forced `unknown` results (section 5, rule 1), which a test pins.
- Hosts are sorted by id and checks by (host, kind, target), bytewise ascending. No map iteration reaches the JSON.

## 7. Vantage

`vantage.status` is one of:

- `ok`: the local tailnet address is present and at least one canary succeeded.
- `unchecked`: the local tailnet address is present and no canary is configured.
- `blind`: the local tailnet address is absent, or canaries are configured and every one failed.

The local test looks for an address in `100.64.0.0/10` on an interface; the remote test runs each canary. No `tailscale` CLI is needed. Blind exits `5` with the document written.

Config shape: `vantage: {id: <slug>, canaries: [{host, kind, target}]}`. A canary names a configured check by its (host, kind, target) triple, and the kind must be `ts_reach`. The `target` is the check's **effective** target after the kind's default port is applied (a `ts_reach` check with no `port` is `:9100`), before any overlay override. No canaries means `unchecked`.

Test note: a canary written `:9100` resolves to a `ts_reach` check configured with no `port`; a canary `:9101` does not resolve to that check and fails `validate`; a canary naming a check that does not exist, or a non-`ts_reach` kind, fails `validate`.

## 8. Files

Config (`simplex.config/v0`), public, slugs only. Strict decoding: unknown keys and unknown major versions are errors.

```yaml
apiVersion: simplex.config/v0
vantage:
  id: lab
  canaries:
    - {host: spoke, kind: ts_reach, target: ":9100"}
hosts:
  - id: spoke
    checks:
      - {kind: ts_reach, expected: light}              # port optional
      - {kind: node_exporter, expected: light}
      - {kind: kube_apiserver, expected: dark}
  - id: edge
    checks:
      - {kind: prom_up, expected: light, path: /metrics}  # allowlist only
holds:
  - host: spoke              # slug or "*"
    kind: ts_reach           # kind or "*"
    reason: planned reboot   # required, scrubbed in CI
    until: "2026-11-20T00:00:00Z"  # RFC 3339 string, required; quote it
tailscale:                   # optional, off by default (section 15)
  localapi: true
  socket: /var/run/tailscale/tailscaled.sock   # absolute path only
```

| Field | Required | Rule |
| --- | --- | --- |
| `apiVersion` | yes | `const simplex.config/v0` |
| `declaration` | no | optional digest (`^sha256:[0-9a-f]{64}$`) or `null`; copied verbatim into emitted documents |
| `vantage.id` | yes | slug |
| `vantage.canaries` | no | check references; each names a configured `ts_reach` check |
| `hosts[]` | yes, at least 1 | each `id` unique |
| `hosts[].checks[]` | yes, at least 1 | `kind` and `expected` required; `port` optional; `path` only on `prom_up` |
| `holds[]` | no | `host`, `kind`, `reason`, `until` all required |
| `tailscale` | no | when the block is present, `localapi` (boolean) is required; `socket` is optional (an absolute path, default the platform socket; a host:port, a URL, a relative path or a path starting `//` is a config error); see section 15 |

`example.yaml` in the repo root is a config document with public slugs only. It validates against the config schema in CI.

Overlay (`simplex.overlay/v0`): public shape, private values, never tracked (`simplex.overlay.yaml`, `*.overlay.yaml`, `*.overlay.yml`, `*.overlay.json`, or a file named exactly `overlay.yaml`, `overlay.yml` or `overlay.json`; see section 14). Path from `--overlay` or `SIMPLEX_OVERLAY`. Keyed by host slug.

```yaml
apiVersion: simplex.overlay/v0
hosts:
  edge:
    address: "<tailnet address or name>"
    lan_address: "<optional>"
    overrides:                 # optional, per (kind, target)
      - {kind: prom_up, target: ":9090/-/ready", path: /metrics}
```

An override matches the host's check by `kind`, and by `target` when given; `port` and `path` it sets replace the config's values, and the document `target` shows the effective form. A check that needs an address with no overlay entry fails closed: exit `3`, naming the missing slugs. Expired holds are ignored and `validate` warns.

## 9. Document

```json
{
  "apiVersion": "simplex.probe/v0",
  "generated_at": "2026-11-13T18:00:00Z",
  "observed": true,
  "valid_for": 120,
  "declaration": null,
  "vantage": {"id": "lab", "status": "ok"},
  "overall": "YELLOW",
  "hosts": [
    {"id": "edge", "severity": "YELLOW", "reasons": ["http_unexpected_status", "prom_pair_degraded", "unexpected_dark"]},
    {"id": "lab", "severity": "GREEN", "reasons": []}
  ],
  "checks": [
    {"host": "edge", "kind": "prom_up", "target": ":9090/metrics", "result": "down",
     "severity": "YELLOW", "expected": "light",
     "reasons": ["http_unexpected_status", "prom_pair_degraded", "unexpected_dark"]},
    {"host": "lab", "kind": "prom_up", "target": ":9090/-/ready", "result": "up",
     "severity": "GREEN", "expected": "light", "reasons": []}
  ]
}
```

`generated_at` is UTC, second precision, ending in `Z`. `--now` pins it and the hold clock together. `observed` is `false` when no first-hand observation occurred (every check is `unknown` and the document keeps its fail-closed non-GREEN severity, such as `YELLOW` with `probe_unknown` or `RED` with `vantage_blind`). Expected silence is the exception: when the vantage is not blind and every check is `unknown` yet `overall` is `GREEN` (all expected dark or held), `observed` is `true`, because the silence matched the expectation. `valid_for` is an integer count of seconds (`>= 1`) for which the producer stands behind the document (`2 * --interval` in `serve`, `--valid-for` in `check`, default `120`). `declaration` is copied verbatim from config (`^sha256:[0-9a-f]{64}$` or `null` when undeclared). Additive changes within `v0`; consumers refuse unknown majors via the required `apiVersion`.

## 10. Exit codes

| Code | Meaning | Document written |
| --- | --- | --- |
| 0 | GREEN | yes |
| 1 | YELLOW | yes |
| 2 | RED | yes |
| 3 | config or usage error | no |
| 4 | runtime or I/O error | no |
| 5 | vantage blind (`overall: RED`) | yes |

No error path exits 0, 1 or 2. Under `--json`, every non-zero error exit (3, 4) writes one `{"error":{"code","message"}}` line to stderr. `serve` never exits on severity: `0` normally, `3` or `4` for config, bind or I/O. Only `main` maps errors to codes.

`validate --json` (S1) prints `{"findings":[{"level","path","message","line"}]}` to stdout, `level` being `warning` or `error`. It exits `0` with only warnings and `3` with any error; the error line still goes to stderr.

## 11. Document file and fixtures

A downstream consumer, such as a query surface, reads the document from a file and never runs `simplex`.

- `--out PATH` on `check` and `serve` writes the `--json` document to `PATH`: temp file in the same directory, `fsync`, atomic `rename`. A reader never sees a partial document. Mode `0644`. Slugs only.
- Exits `0`, `1`, `2` and `5` write the document. Exits `3` and `4` never write, so the last good file stays in place and a reader detects staleness from `generated_at`.
- **Writer of record is `serve --out`.** It uses the same snapshot as `/metrics` and writes every interval. A timer running `check --json --out` is the supported fallback.
- A failed write is an I/O error: exit `4`, and the temp file is removed.

**Fixture layout (frozen):** one directory per case, `testdata/<case>/{config.yaml,document.json,exit}`. `exit` holds the integer exit code and a newline. `document.json` is present exactly when `exitcode.WritesDocument(exit)` is true, so the error cases (exit 3 and 4) have `config.yaml` and `exit` only. Documents are built as if `--now 2026-11-13T18:00:00Z`. Schema-level negative cases live under `internal/conformance/testdata/`, not `testdata/`.

S1 tests for `--out`: the temp file is in the target directory; the target is replaced by rename, never truncated in place; a prior good file is byte-identical after an exit 3 or 4 run; exit 5 writes a document with `vantage.status: blind`; mode is `0644`; no temp file remains after success or failure; `serve --out` writes the bytes the `/metrics` snapshot was built from.

## 12. CLI contract

- Commands: `check`, `validate`, `serve`, `matrix`, `version`. Global flags: `--config`, `--overlay`, `--json`, `--now`, `--out`.
- `check` prints the table by default; `--json` prints the `simplex.probe/v0` document. Exit codes are identical in both modes.
- Table columns, in order: `HOST | CHECK | EXPECTED | RESULT | SEVERITY | REASONS`. Reasons are joined with `, ` and truncated to `+N` when the column would overflow. `NO_COLOR` disables color; severity is never carried by color alone.
- `validate` prints `path[idx].field: message (config line)`, exit `0` with warnings, `3` with errors.

### Streams

`stdout` carries only rendered output: the table, the `--json` document, `validate` findings, the `version` line. `stderr` carries diagnostics: errors, warnings, and the error object of section 10. The two are never mixed, so piping stdout stays parseable in every mode.

### Global flags

| Flag | Commands | Meaning |
| --- | --- | --- |
| `--config PATH` | `check`, `validate`, `serve` | config file; default `simplex.yaml` in the working directory |
| `--overlay PATH` | `check`, `validate`, `serve` | overlay file; resolution order is this flag, then `SIMPLEX_OVERLAY`, then `simplex.overlay.yaml` when present |
| `--json` | `check`, `validate`, `version` | print the document, the findings JSON, or the JSON version object instead of the human form |
| `--now RFC3339` | `check`, `validate` | pins `generated_at` and the hold clock together (section 11); used for reproducible fixtures |
| `--out PATH` | `check`, `serve` | write the `--json` document to a file (section 11) |
| `--valid-for N` | `check` | document validity lifetime in integer seconds (`>= 1`, default `120`) |

Three overlay situations, per command:

- `check` and `serve` need addresses to dial: with a resolved overlay path that cannot be read, or with any check that resolves to no overlay entry, the run fails closed (exit 3), naming the missing slugs per section 8.
- `validate` resolves the overlay the same way. With a resolved path it loads it and resolves every check against it; an unreadable overlay file, or a host with no entry, is an error (exit 3). With no overlay path resolved at all it emits one warning (`no overlay found: addresses not checked`), skips the resolve step, and exits 0.
- An explicitly named `--overlay` file that cannot be read is exit 3 on every command that takes the flag.

`--config` pointing at a missing or invalid file is exit 3.

### Cell contents and color

- The `CHECK` cell is `kind` and `target` separated by one space, using the effective target after overlay overrides (section 8). The `HOST` and `EXPECTED` cells carry the slug and the configured expectation. A held check keeps its real result in `RESULT` and carries `held` among `REASONS`.
- Severity color applies only when stdout is a terminal and `NO_COLOR` is unset; the severity word is always printed. `EXPECTED`, `RESULT` and `REASONS` are never colored, so greyscale output loses nothing but emphasis.

### Help

- Bare `simplex` and `simplex help` print the command index: one line per command with a one-sentence purpose. Global flags are listed once here.
- `simplex <command> --help` fits one screen: purpose, flags with defaults, the exit codes that command can produce, and whether it writes a document.

### validate output

- Findings print in config order, one per line, in the frozen `path[idx].field: message (config line)` form, to stdout. Both warnings and errors appear.
- With any error, a summary line naming the finding count goes to stderr and the exit is `3`; with warnings only the exit is `0`.
- `validate --json` prints `{"findings":[{"level","path","message","line"}]}` to stdout (section 10): one object per finding, `level` is `warning` or `error`, `line` is the 1-based config line when known and `0` otherwise.

### version

- `simplex version` always prints `simplex <version> (commit <sha>, built <date>)` and exits `0` in every state.
- A build that did not stamp its metadata (a plain `go build`) uses the fallbacks `dev` for the version and `unknown` for the commit and the build date, so the line is `simplex dev (commit unknown, built unknown)`. The parenthetical is never dropped.
- `simplex version --json` prints `{"version": "...", "commit": "...", "built": "..."}` on one line, with the same fallback values.

### Error style

- Errors print `<what>: <why> (<hint>)`, one line, no stack traces: `config hosts.yaml: unknown key "pot" (line 7)`. A usage error names the offending flag or field; a config error names the file and field path as in `validate` output.
- Under `--json`, error exits (3 and 4) additionally write the `{"error":{"code","message"}}` object of section 10 to stderr.

### serve

`simplex serve` runs the same pass as `check` on an interval and serves the latest result as Prometheus metrics. It has no `--json` flag: its startup errors are one plain text line (`simplex: <what>`), and its journal lines use field paths only.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--listen ADDR` | `127.0.0.1:10081` | address for `GET /metrics`; loopback only unless `--unsafe-allow-non-loopback` is given |
| `--interval DURATION` | `30s` | time between pass starts; runs never overlap, and an overrun skips the slots it missed |
| `--deadline DURATION` | `15s` | time one pass may take; must be positive and at most `--interval` |
| `--unsafe-allow-non-loopback` | off | allow a `--listen` address that is not loopback; prints a warning on every start that binds a non-loopback address, because `/metrics` has no authentication |

`--config`, `--overlay` and `--out` are as in the global flags table; with `--out`, `serve` is the writer of record for the document file (section 11).

- **Loopback rule.** Only `localhost` and loopback IP literals count as loopback. Names are never resolved, so the answer does not depend on a lookup. An empty host (`:10081`, which binds all interfaces), `0.0.0.0` and `[::]` are not loopback and are refused without the flag; the flag on a loopback address prints no warning, since nothing is exposed. The flag name is explicit by design and is never inferred from a hostname.
- **Surface.** `GET /metrics` only. Any other method on it is `405` with `Allow: GET` (`HEAD` included), every other path is `404`, and there are no debug handlers. The metrics are the series in `docs/metrics.md`.
- **Exit codes.** `0` after `SIGINT` or `SIGTERM` (the pass in flight finishes). `3` for a bad flag, or a config or overlay that does not load, checked before anything is bound. `4` when the address cannot be bound or the server fails, naming the address. `serve` never exits on severity.
- **After startup, failures are non-fatal.** A failing pass is counted in `simplex_run_errors_total` and logged; the last good snapshot stays served, so `simplex_document_age_seconds` shows an aging document rather than a gap. A failed `--out` write counts as a failed pass.
- **Logging is by field path only.** A journal line names where a pass failed (for example `config vantage.canaries[0].host`), never a message or a value from a private file. A startup failure prints the same field path and points at `simplex validate`. A path that is not a defined field name, an index or a host slug is dropped.
- Per-command flags beyond the global ones must not shadow or reparse what a global flag already decides.

### matrix

`simplex matrix --rows DIR` reduces saved multi-vantage rows into one `simplex.matrix/v0` document on stdout. It is an offline replay and golden tool; it writes no file, reads no config and overlay, and takes no other flag.

- **Input.** Every `*.json` file directly in `DIR` is read in lexical order; other entries are ignored. A file is a JSON array of row objects, one row object, or a `simplex.probe/v0` document whose checks become rows (`vantage.id`, check `host`, check `kind` as the fabric, and check `result`). A row is `{vantage, host, fabric, result}`; an omitted fabric is `mesh`.
- **Normalization.** Vantage, host and fabric are trimmed and lowercased; rows without a vantage or host are dropped; a result other than `up`, `down` or `unknown` becomes `unknown`; duplicate `(vantage, host, fabric)` rows collapse to the worst result, ordered `down` worse than `unknown` worse than `up`. Vantages, hosts and fabrics are sorted.
- **Quorum and tie.** Each host takes one worst vote per vantage. The default quorum is a strict majority `n/2+1` of the vantages in the rows, at least one; an even-node tie resolves to `unknown`. A fabric status uses the same rule over the rows on that fabric. Host and fabric counts are emitted alongside the verdict.
- **Findings.** `partition` when a host has both `up` and `down` votes; `quorum_short` when no side reaches quorum; `fabric_split` when a host's fabric verdicts disagree; `self_partitioned` when a vantage votes the opposite of a host's quorum verdict on at least `quorum` hosts. Findings are sorted by kind, host and vantage.
- **Exit codes.** `0` on success; `3` for a missing `--rows`, an empty directory, or a malformed row or probe file; `4` for an I/O error reading the directory or a file, or writing stdout. The schema is `schema/simplex.matrix.v0.schema.json`.

## 13. Naming freeze

Frozen at S0: commands `check`, `validate`, `serve`, `version`; flags `--json`, `--now`, `--out`, `--config`, `--overlay`. Frozen at S2: the `serve` flags `--listen`, `--interval`, `--deadline` and `--unsafe-allow-non-loopback`, and the default listen address `127.0.0.1:10081`. Frozen at S3: the `matrix` command, its `--rows` flag, the `simplex.matrix/v0` document and finding kinds. Also frozen: schema file names; document and config field names; the check kinds and reason codes above; the `simplex_` metric prefix. Changes after S1 are breaking.

## 14. Public-tree scrub

Every tracked text file is scanned in CI. The allowlist is exact; anything else fails the job.

| Allowed | Why |
| --- | --- |
| `127.0.0.0/8` (any 127.x address) | loopback, in tests and the loopback listen default |
| `0.0.0.0` | wildcard bind, mentioned only to forbid it |
| `255.255.255.255` | broadcast literal, documentation |
| the CIDR literal `100.64.0.0/10` | CGNAT range, needed by blind detection |

- The three TEST-NET blocks of RFC 5737 are warnings, allowed only in docs and fixtures as placeholders.
- Everything else fails: other IPv4 and IPv6 literals, `*.ts.net` and `*.tailnet` names, `*.local`, `*.lan`, private keys, GitHub, cloud and Slack tokens, JWTs, bearer tokens, and `/Users/...` or `/home/...` paths.
- Workflows are pinned: every `uses:` in `.github/workflows/` is a 40-character commit SHA (the version goes in a trailing comment), a docker image digest, or a local path, and nothing is run or installed at `@latest`, `@main` or `@master`. A tag or a branch can move under a pinned workflow; a commit cannot.
- Emails must end in `example.com`, `example.org` or `users.noreply.github.com`.
- No internal names: no tracked file and no tracked path may contain, as a whole word in any case, a name from the list kept in `internal/treegate`. The list is stored as SHA-256 hashes of the lowercased words so the repository does not publish what it forbids, and a failure reports the path (with listed words masked), the line and a hash prefix, never the word. A word is a maximal run of ASCII letters and digits, so `a-b` is checked as `a` and `b`. The gate runs in the normal test job on every platform, and it never skips: with no repository to list (a source archive, say) it fails, because a gate with nothing to scan has not passed. A reviewed use of a listed word in ordinary prose is allowed by an explicit `path|hash-prefix` entry in the test, which has to be justified in review.
- `docs/semantics.md` is the only file allowed to be named `semantics.md`. A copy anywhere else fails, because a copy drifts from the contract.
- A tracked file fails if its base name is `simplex.overlay.yaml`, ends in `.overlay.yaml`, `.overlay.yml` or `.overlay.json`, or is exactly `overlay.yaml`, `overlay.yml` or `overlay.json`, anywhere in the tree (test data included). Anything under `.simplex/` fails too. The overlay schema is allowed by its exact path. Code, tests and packages may use the word (`internal/overlay`); fixtures and fuzz seeds that carry overlay-shaped data use other names, such as `private.yaml` or `seed-*`. The address and hostname scrub above is unchanged and stays the second line of defence for overlay-shaped data under any name.

## 15. Tailscale enrichment

Optional, off by default, Linux unix socket only. A `ts_reach` connect says whether a port answered; the tailnet daemon on the vantage also knows whether the control plane thinks the peer is online and whether traffic goes direct or through a relay. With `tailscale: {localapi: true}` in the config, Simplex reads that and attaches it to each `ts_reach` check as reason codes.

| Code | Group | Emitted when |
| --- | --- | --- |
| `ts_peer_online` | peer state | the peer is in the daemon's list and reported online |
| `ts_peer_offline` | peer state | the peer is in the daemon's list and reported offline |
| `ts_peer_unmatched` | peer state | no peer in the list matches this host's overlay address |
| `ts_path_direct` | path | the peer is reported with a direct path |
| `ts_path_relayed` | path | the peer has no direct path and is reported with a relay |

- **Informational only.** Enrichment never changes `result`, `severity`, the rollup or the exit code. It explains a verdict; it never makes one. (Letting the daemon's state turn an `unknown` into a `down` is a separate, later contract decision.)
- **Scope.** Only `ts_reach` checks carry the codes. A check carries at most one code from each group; an unmatched peer carries no path code, and an offline peer carries one only if the daemon still reports a path. `docs/metrics.md` exports all 21 reason codes per check as a one-hot, so these five appear as 0 or 1 on every check.
- **Matching.** A peer is matched to a host by the host's overlay address, an IP literal or a DNS name (with or without a trailing dot, case-insensitive), compared in memory. The matched address and name are never copied into a document, a metric, a log or an error.
- **Access model.** One request per run, `GET /localapi/v0/status`, with a constant path and method and no body, over a unix socket at the configured absolute path (default `/var/run/tailscale/tailscaled.sock`). No root, no capabilities, no `tailscale` command or any process execution, no mutating call, and the socket file is never created, chmodded, moved or removed. The request has a 2 s timeout inside the run deadline, so a slow daemon cannot hold a pass past it. The response is capped at 4 MiB, decoded into a minimal structure and reduced to booleans; no payload text reaches an error or a log.
- **Fail soft.** If enrichment is enabled and the socket is missing, unreadable, slow, oversize or malformed, the run adds no enrichment codes, prints one warning by field path (`tailscale`), and otherwise runs as if the block were absent. It never fails the run.
- **Not covered.** macOS desktop app variants, which expose a loopback port rather than a unix socket, stay on the plain `ts_reach`. Using `BackendState` to harden the vantage test is a later, separate decision.
