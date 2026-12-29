# AGENTS.md — Nutrition Tracker

## Architecture & Stack

- **Single Go 1.27 binary** (`cmd/nutritiontracker`, `internal/*`) backed by SQLite (`modernc.org/sqlite`, WAL mode, FTS5).
- **No Python runtime**: the repository was rewritten from FastAPI/Python to Go. Never invoke legacy `python -m scripts.*`, `pip`, `pytest`, `alembic`, `ruff`, `mypy`, or `app/*` paths.
- Key packages:
  - `cmd/nutritiontracker/` — `serve`, `import`, `db`, and root CLI entrypoint
  - `internal/cli/` — HTTP API client CLI (`cobra`/`pflag`), local date/time parsing, config loader
  - `internal/api/`, `internal/auth/`, `internal/service/`, `internal/repo/`, `internal/model/` — HTTP server, bearer auth, business logic, SQLite queries, schemas
  - `internal/sources/sources.go` — canonical food source registry (18 sources, tiers 0–4)
  - `internal/provider/` — dataset importers and database maintenance (`MergeFoodNutrients`, `MigratePersonalData`, `RecomputeNutrientSnapshots`, `RebuildFoodDatabase`)

## Build, Lint & Test Gates

Always run the full Go quality gate after editing Go code (not needed for pure shell/doc edits):

```bash
make fmt && make check   # gofmt -s -w cmd internal && go vet ./... && golangci-lint run ./... && go test -race ./...
make build               # builds build/nutritiontracker
```

Strict `.golangci.yml` (v2) rules to satisfy on the first pass:
- `noctx`: always use `http.NewRequestWithContext`, `db.QueryContext`, `db.QueryRowContext`, `db.ExecContext` (never `http.Get` or `db.Query`).
- `bodyclose` & `sqlclosecheck` & `errcheck`: close HTTP response bodies and `*sql.Rows` with checked/discarded errors: `defer func() { _ = resp.Body.Close() }()` and `defer func() { _ = rows.Close() }()`, and always check `rows.Err()`. Check type assertions (`v, ok := x.(T)`).
- `errorlint`: use `errors.Is(err, sql.ErrNoRows)` and `errors.As(...)` instead of `==` on sentinel errors.
- `gosec`: annotate intentional user-configured client HTTP requests (`http.Client.Do`) with `// #nosec G704 -- <reason>` when passing a caller-supplied URL.
- `gofmt` / `goimports`: keep imports grouped (stdlib, blank line, third-party/local) and formatted.

## Data Import & DB Maintenance CLI

Use the `nutritiontracker` binary (or `go run ./cmd/nutritiontracker` / `build/nutritiontracker`):

```bash
nutritiontracker import off <jsonl-or-gz-or-parquet> --country en:united-states --db <path>
nutritiontracker import usda <path> [--csv-dir <dir>] [--source <code>] --db <path>
nutritiontracker import <cronometer|cofid|afcd|cnf|frida> <path> --db <path>

nutritiontracker db recompute-snapshots --db <path>
nutritiontracker db migrate-personal-data <source-db> <target-db>
nutritiontracker db merge-nutrients <target-food-id> <reference-food-id> --db <path>
nutritiontracker db repoint-diary-entry <entry-id> <new-food-id> --db <path>
nutritiontracker db rebuild --output <out-db> [dataset flags...]
```

## CLI Conventions & Flag Traps

Global persistent flags (`--config`, `--base-url`, `--token`, `--json`) work on any client command (precedence: flags > `NT_*` env vars > `~/.config/nutritiontracker/config.json` > defaults):

- **Diary logging (`diary add`)**: takes **positional** `FOOD_ID AMOUNT UNIT` (not `--food`/`--amount`/`--unit`).
  - Natively convertible units: weight (`g`, `kg`, `mg`, `oz`, `lb`), volume (`ml`, `l`, `cup`, `tbsp`, `tsp`, `fl_oz`), or portion (`serving`, `servings`, `piece`, `slice`) **only when the food has `serving_quantity` + `serving_unit`**.
  - For household/custom units (e.g. `slices`, `scoop`, `can`) or foods without serving metadata, log normalized base weight/volume (`g`/`ml`) and preserve the original portion with **both** `--custom-quantity <num>` and `--custom-unit-name <name>`.
  - `--amount-method` accepts `measured`, `estimated`, or `unspecified`.
  - `--date` and `--when` **cannot be combined**. Use `--when "yesterday 12:30"`, `--when "30m ago"`, or `--when now` for occurrence time; `--date` accepts `YYYY-MM-DD`, `today`, `yesterday`, or `tomorrow`.
  - To remove custom unit metadata while keeping base amount/unit, run `nutritiontracker diary update <ENTRY_ID> --clear-custom-unit` (cannot combine with `--custom-quantity`/`--custom-unit-name`).
- **Generic queries (`query`)**: `nutritiontracker query PATH --param KEY=VALUE` (repeatable `--param`). `PATH` must start with one `/` and **must NOT contain `?`** (query strings in `PATH` are rejected).
- **Negative integer flags (Cobra/pflag)**: always use `=` syntax for negative values, e.g. `--mood-pleasantness=-2 --mood-energy=-1 --mood-motivation=-1` (a space causes pflag to parse `-2` as a shorthand flag).
  - Mood events require **both** `--mood-pleasantness` (`-3..3`) and `--mood-energy` (`-2..2`); optional `--mood-label CATEGORY[:INTENSITY]` (repeatable, intensity `1..3`), `--mood-stress` (`0..4`), `--mood-motivation` (`-2..2`), `--mood-context` (repeatable).
- **Stats**: `nutritiontracker --json stats daily [DAY]` takes `DAY` (`today`, `yesterday`, `YYYY-MM-DD`) as a **positional argument** (no `--date` flag).
- **Non-interactive deletes**: destructive `delete` commands prompt for confirmation unless `--yes` is passed. Deleting an event type that has events also requires `--cascade` (`nutritiontracker events types delete <TYPE_ID> --cascade --yes`).

## REST API & Data Contracts

- **Diary create (`POST /diary/{YYYY-MM-DD}/entries`)**:
  - Path `{date}` must be `YYYY-MM-DD` (relative names like `today` are CLI-only).
  - `eaten_at` (when sent) must be RFC3339 with an explicit UTC offset (`2026-08-15T22:30:00-07:00` or `Z`); naive timestamps are rejected with 422.
  - `{date}` in the URL **must match the local calendar date in `eaten_at`** (`eaten_at` kept in the caller's local offset — do NOT convert `eaten_at` to UTC before formatting or before extracting `{date}`, because late-evening local times cross midnight in UTC). The server stores and returns `created_at` in UTC (`Z`).
  - `custom_quantity` and `custom_unit_name` must always be provided together (both non-null, or both absent/null).
- **Diary update (`PATCH /diary/entries/{entry_id}`)**:
  - `custom_quantity` and `custom_unit_name` must always be updated together; to clear them, send **both** `"custom_quantity": null` and `"custom_unit_name": null`.
- **Events create (`POST /events`)**:
  - Uses `"event_type_id"`, `"date"` (`YYYY-MM-DD`), and optional local wall-clock `"at"` (`HH:MM` or `HH:MM:SS`, no timezone offset), plus optional `"value"`, `"unit"`, `"notes"`, `"mood"`.
- **Nutrients (`null` vs `0` & `net_carbs_g`)**:
  - `null` (`nil`) means unmeasured/unknown; `0` means measured zero.
  - Summing daily totals across entries (`SumNutrients` / `emptyIsZero=true`):
    - If `entries` is empty (`len == 0`), return `0.0` (non-nil) for every nutrient field.
    - If `entries` is non-empty, sum all non-nil values for each field and round to 2 decimal places (`math.Round(v*100)/100`); if **every** entry has `nil` for a field, the total **must remain `nil`** (while measured `0.0` + `nil` sums to non-nil `0.0`).
  - Effective `net_carbs_g` per entry: if `net_carbs_g` is explicitly reported (non-nil), use it; otherwise if `carbs_g` is reported, derive `max(0, carbs_g - fiber_g - sugar_alcohol_g - allulose_g)` (treating missing deductions as `0`).

## Security, Privacy & Secret Hygiene

- **Two distinct tokens**:
  - `NT_BEARER_TOKEN`: admin / default-user bearer token (server env only).
  - `NT_LOCAL_BEARER_TOKEN`: loopback-only, non-admin token for local CLI configs (`~/.config/nutritiontracker/config.json`). **Never** write `NT_BEARER_TOKEN` into a local CLI config file.
- **Config file permissions & creation (macOS + Linux portable)**: any JSON CLI config containing `"token"` **must be mode `0600`**; `LoadLocalConfig` rejects broader permissions (`mode & 0077 != 0`). Avoid BSD-incompatible `install -m 600 /dev/stdin` or `install -d -m 700` on existing shared dirs like `/tmp`; instead use a `umask 077` subshell (`[[ -d "$dir" ]] || (umask 077 && mkdir -p "$dir")`, write JSON with `NT_LOCAL_BEARER_TOKEN`, and `chmod 600 "$CONFIG_PATH"`).
- **Never print raw tokens**: inspect CLI config with `env -u NT_BEARER_TOKEN nutritiontracker --config <path> config show` (redacts token by default and prevents `NT_BEARER_TOKEN` from masking the file; never `cat` the config file or pass `--show-token` in scripts/logs).
- **No secrets or real hosts in tracked files**: CI runs `gitleaks detect`. Keep real hostnames, IP addresses, SSH key paths, and tokens strictly in gitignored files (`deploy/deploy.env`, `.env`) or runtime environment variables — never commit them to `.env.example`, `deploy/deploy.env.example`, scripts, or docs.
- **Reusable definition privacy (`is_private`)**: event types, foods, recipes, and favorite meals carry `is_private`; live responses expose `event_type_is_private` / `food_is_private` while immutable `food_snapshot` preserves the log-time value.

## Project Skills

The contracts above are authoritative for this repo; load only the single matching skill under `.agents/skills/` when you need full command recipes (no need to load unrelated skills or re-probe every `--help` subcommand):
- `.agents/skills/nutritiontracker-cli-api/SKILL.md` — CLI workflows, REST API payloads, date/timestamp rules, custom units, mood flags, and portable loopback config setup.
- `.agents/skills/nutritiontracker-go-ops/SKILL.md` — Go development, strict `golangci-lint` checklist, nutrient aggregation/snapshot rules, and `import`/`db` maintenance commands.
