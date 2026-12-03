# MySQLVault

> **Your data deserves a safety net.**

**MySQLVault** is a standalone, cross-platform MySQL backup, verification, and recovery utility built in Go. It ships as both a zero-dependency **Command-Line Interface (`mysqlvault`)** and a native **Desktop Workbench (`mysqlvault-desktop`)** powered by Wails v2 and React—operating over a shared pure-Go streaming engine without requiring external `mysqldump` or `mysql` client binaries.

---

## Key Features

- **Pure-Go Streaming Backup Engine:** Exports base tables, explicit column-list multi-row `INSERT` batches (safely skipping `VIRTUAL` and `STORED` generated columns), two-pass views, stored procedures, functions, triggers (emitted after data loads), and scheduled events under `REPEATABLE READ` + `START TRANSACTION WITH CONSISTENT SNAPSHOT`.
- **Managed MySQL & Multi-Version Compatibility:** Tested across **MySQL 5.7, 8.0, and 8.4 LTS**, including managed cloud environments (e.g., Aiven) with `ANSI_QUOTES` session normalization and primary-key-compliant view stand-ins.
- **Three Archive Formats:**
  - `.mvault` *(v1.0 Container)*: Zstandard-compressed, 1 MiB chunked framing with unencrypted JSON metadata headers, 80-byte SHA-256 integrity footers, and optional **AES-256-GCM + Argon2id** authenticated encryption.
  - `.sql.gz`: Standard Gzip-compressed UTF-8 SQL stream.
  - `.sql`: Uncompressed UTF-8 SQL dump compatible with standard `mysql` tooling.
- **Two-Tier Archive Verification:**
  - **Tier-1 (`verify`):** Offline validation of `.mvault` framing, AES-256-GCM AEAD authentication tags, Zstd streams, and SHA-256 checksums.
  - **Tier-2 (`verify --test-restore`):** Isolated live sandbox restore into a temporary `_mvault_verify_<id>` database with automatic cleanup.
- **Streaming Restoration & Remapping:** Tokenizes multi-line SQL statements and `DELIMITER` blocks in bounded memory, supports `--target-db` schema cloning, and enforces pre-flight collision checks (`--force`).
- **OS-Native Credential Vault:** Passwords and scheduled encryption passphrases are stored in the native OS keyring (`Secret Service` / `KWallet` on Linux, macOS Keychain, Windows Credential Manager) and redacted from structured logs.
- **Automated Cron Scheduling & Retention:** Built-in UTC cron scheduler and `mysqlvault daemon` (`systemd` user service included) with `KeepLast` and `MaxAgeDays` pruning.
- **Unified CLI & Desktop GUI:** Both interfaces share the same embedded SQLite ledger (`~/.config/mysqlvault/state.db`) and OS keyring.

---

## Installation

### Ubuntu / Debian (`.deb` Package)

Install the pre-built `.deb` package (includes `/usr/bin/mysqlvault`, `/usr/bin/mysqlvault-desktop`, desktop launcher, application icons, and the `systemd` user unit):

```bash
sudo apt install ./dist/v1.0.0/mysqlvault_1.0.0_amd64.deb
```

### Build from Source

**Prerequisites:** Go 1.23+, Node.js 20+ (for the desktop frontend), and `libgtk-3-dev` / `libwebkit2gtk-4.1-dev` on Linux.

```bash
# Build CLI only (CGO_ENABLED=0)
make build-cli

# Build Desktop GUI (Wails v2 + React)
make build-desktop

# Build full v1.0.0 cross-platform release bundle + Ubuntu .deb
make release VERSION=v1.0.0
```

---

## Quickstart

### Command-Line Interface (`mysqlvault`)

```bash
# 1. Register and test a MySQL server profile (password stored in OS keyring)
mysqlvault connect add \
  --name prod-db \
  --host db.example.com \
  --port 3306 \
  --user backup_user \
  --tls true

# 2. Discover accessible schemas
mysqlvault db list --conn prod-db

# 3. Create an encrypted, Zstd-compressed .mvault backup
mysqlvault backup create \
  --conn prod-db \
  --db app_production \
  --format mvault \
  --encrypt

# 4. Run Tier-1 cryptographic verification (or add --test-restore for Tier-2 sandbox check)
mysqlvault verify ~/MySQLVault/backups/app_production_20261203_224131.mvault

# 5. Restore into a separate staging database
mysqlvault restore \
  --file ~/MySQLVault/backups/app_production_20261203_224131.mvault \
  --conn prod-db \
  --target-db app_staging
```

See [`docs/CLI_MANUAL.md`](docs/CLI_MANUAL.md) for the complete command reference, exit codes, JSON automation recipes, and environment variables.

### Desktop Workbench (`mysqlvault-desktop`)

Launch **MySQLVault** from your application menu or run:

```bash
mysqlvault-desktop
```

- **Keyboard Navigation:** Switch views rapidly with `Alt+1` through `Alt+6` (Overview & History, Connections, Create Backup, Restore, Verify Integrity, Schedules).
- **Archive Inspector:** Click any row in **Overview & History** to inspect file paths, copy SHA-256 digests, or trigger 1-click verification and restoration.

### Automated Background Scheduler (`systemd`)

```bash
# Register a nightly schedule with retention pruning
mysqlvault schedule add \
  --name nightly-prod \
  --conn prod-db \
  --db app_production \
  --cron "0 2 * * *" \
  --keep-last 7 \
  --max-age-days 30 \
  --encrypt

# Enable the background daemon
systemctl --user enable --now mysqlvault.service
```

---

## Architecture Overview

MySQLVault follows a **Hexagonal (Ports & Adapters)** layout:

```text
mysqlvault/
├── cmd/
│   ├── mysqlvault/            # Cobra CLI & headless scheduler daemon
│   └── mysqlvault-desktop/    # Wails v2 desktop application entrypoint
├── internal/
│   ├── app/                   # Application orchestration, locks, lifecycle coordination
│   ├── core/
│   │   ├── backup/            # Pure-Go consistent-snapshot SQL streaming exporter
│   │   ├── restore/           # Bounded-memory SQL tokenizer & streaming executor
│   │   ├── mvault/            # .mvault v1.0 binary framing, header & integrity footer
│   │   ├── verify/            # Tier-1 AEAD/SHA-256 & Tier-2 sandbox restore verifiers
│   │   ├── compat/            # Server version, privilege & storage engine inspection
│   │   ├── scheduler/         # UTC cron evaluator & retention pruning engine
│   │   └── domain/            # Core entities and typed sentinel errors
│   ├── security/
│   │   ├── crypto/            # Argon2id KDF & chunked AES-256-GCM stream cipher
│   │   ├── keyring/           # OS-native keyring adapter
│   │   └── redact/            # Structured slog secret redaction handler
│   ├── storage/
│   │   ├── sqlite/            # Embedded SQLite state, history & schedule store
│   │   └── fs/                # Atomic staging files & storage pre-flight checks
│   ├── cli/                   # Cobra commands, TTY progress & --json presenters
│   └── gui/                   # Wails IPC bridge & real-time job event emitter
├── frontend/                  # React 18 + TypeScript + Tailwind CSS desktop UI
├── docs/                      # CLI User Manual (CLI_MANUAL.md)
└── scripts/                   # Icon generator, .deb packager & release scripts
```

---

## Testing

```bash
# Run race-detector unit tests
make test

# Run live / Testcontainers integration suite (MySQL 5.7, 8.0, 8.4)
make test-integration
```

---

## License

Open-source software. See `LICENSE` for details.