# ADR 0001: Tech stack and Docker setup

Status: **Proposed** (the owner decides; new libraries need approval)
Date: 2026-11-28

## Context

- One user. Used once a month. Data size is small (about 13,000 transactions in
  12 years; maybe 2,000 rows per year from now on).
- Must run on the current Mac now, and on a Mac mini with Docker later.
  iPhone viewing later.
- Security is the top reason for this project: few dependencies, no outside
  network calls, data in one local folder.
- The owner's main language is **Go**. The owner is also learning
  **Kotlin (Spring Boot)** and **SwiftUI**.
- The steps are run by an AI through a **CLI** (spec 3.5).

## Options

| | A. Go single binary | B. Kotlin + Spring Boot | C. Python scripts + notebook |
|---|---|---|---|
| Fit with CLI-first design | Very good | OK (CLI is not natural for Spring) | Good |
| Dependencies / attack surface | Small | Large (JVM + many jars) | Medium |
| Memory on Mac mini | ~20 MB | ~300 MB+ | Medium |
| Speed of building it (owner knows it) | Fast | Slower (learning) | Fast |
| Learning value for the owner | Low | High | Low |
| Long-term maintenance | Easy (one binary) | Medium | Hard (env drift) |

## Decision (proposal)

**Option A: one Go program that is both the CLI and the web server.**

```
kv import ... / kv review / kv close     ← CLI (used by the owner and the AI Skill)
kv serve                                 ← web UI on 127.0.0.1:8080
```

| Part | Proposal | New dependency? |
|---|---|---|
| Language | Go (current stable) | — |
| Database | SQLite, one file in the data folder | Yes: `modernc.org/sqlite` (pure Go, no cgo, easy to build for arm64 Linux in Docker). Alternative: `mattn/go-sqlite3` (cgo). |
| Shift_JIS | `golang.org/x/text/encoding/japanese` | Yes (Go team module) |
| DB migrations | Plain SQL files embedded with `embed`, applied in order | No |
| Web UI | Server-side `html/template` + a small chart library, **served from the binary (no CDN)** | Yes: one chart library, for example uPlot (small) or Chart.js (more features) |
| Config | TOML or JSON in the data folder | TOML needs a library; JSON needs none |
| Holiday calendar (only if Q1 = yes) | Cabinet Office holiday CSV, copied into the repo and updated once a year | Data file only |
| Tests | Go standard `testing`, table tests, golden files | No |

### Why not Kotlin / Spring Boot for the core

Spring Boot is a good thing to learn, but this tool holds your real financial
history and you will depend on it every month. Learning a new stack **on the
critical path** adds risk to the first close without ME (closing month 2026-12,
which ends on 2026-12-24). It also adds many dependencies, which goes against
the security goal.

Better places to learn:

- **SwiftUI**: an iPhone viewer app (phase 3) that reads a small JSON API from
  `kv serve`. This is a real need, and it is separate from the core data logic.
- **Kotlin**: a second implementation of one parser, or a later service, if you
  want. Not needed for the goal.

## Data folder

```
~/kame-vault-data/            (outside the repo; FileVault-encrypted disk)
  kv.sqlite
  config.local.toml           (account mapping, card last 4 digits, etc.)
  inbox/                      (AI and owner drop downloaded CSVs here)
  raw/<source>/<sha256>.csv   (archived originals, read-only)
  backup/
```

The folder path is set by `KV_DATA_DIR`. Files are created with mode `0600`.

**[Open]** Backup encryption: Time Machine with encryption may be enough.
If we copy backups to another place, we should encrypt them (for example with
`age`). This is a new tool, so it needs approval.

## Docker setup (for the Mac mini)

On the current Mac, run the binary directly. Docker is not needed yet.
On the Mac mini:

```dockerfile
# build
FROM golang:1-bookworm AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kv ./cmd/kv

# run
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/kv /kv
USER nonroot
ENTRYPOINT ["/kv", "serve", "--addr", "0.0.0.0:8080"]
```

```yaml
# compose.yaml
services:
  kv:
    build: .
    ports:
      - "127.0.0.1:8080:8080"     # localhost only (spec N2)
    volumes:
      - ${KV_DATA_DIR}:/data
    environment:
      KV_DATA_DIR: /data
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    restart: unless-stopped
```

Notes:

- Pin base images by digest when we build for real.
- Docker Desktop is free for personal use. OrbStack or Colima are lighter options.
  Any of them is fine; this needs no code change.
- iPhone access: later, put Tailscale on the Mac mini **host** (not in the
  container) and expose port 8080 only on the tailnet. Separate decision (spec N2).
- The app makes no outbound calls, so the container does not need internet.

## Consequences

- Good: one binary, few dependencies, fast to build, easy to move to the Mac mini.
- Good: the AI Skill only calls `kv` commands, so it works with any AI provider.
- Bad: little Kotlin learning in this project. SwiftUI learning is still possible.
- Bad: server-side HTML is simple but less rich than a SPA. This is enough for
  a monthly check.

## Approvals needed from the owner

1. Option A (Go) or another option.
2. `modernc.org/sqlite` or `mattn/go-sqlite3`.
3. `golang.org/x/text`.
4. Chart library (uPlot or Chart.js), vendored into the repo.
5. Later: Docker runtime choice, Tailscale, backup encryption tool.
