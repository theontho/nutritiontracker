---
name: nutritiontracker-cli-api
description: Operational reference for the nutritiontracker CLI and HTTP REST API, including custom diary units, local dates and UTC-offset timestamps, mood events, query/delete flags, and secure loopback CLI config setup.
---

# Nutrition Tracker CLI & HTTP API Reference

Use this skill when writing scripts, clients, or integrations that call the `nutritiontracker` CLI or HTTP REST API.

## 1. Local CLI Config & Secret Hygiene

- Config file format (`~/.config/nutritiontracker/config.json` or `--config <path>` / `NT_CONFIG`):
  ```json
  {"base_url":"http://127.0.0.1:8000","token":"<NT_LOCAL_BEARER_TOKEN>"}
  ```
- **Credential separation**: always write `NT_LOCAL_BEARER_TOKEN` (loopback-only, non-admin) into local CLI configs — **never** `NT_BEARER_TOKEN` (admin token).
- **Safe portable creation recipe** (works identically on macOS BSD and Linux GNU, handles `/tmp` or missing parent dirs, no Python, no `0644` window, no token in `ps` argv; avoid `install -m 600 /dev/stdin` and `install -d -m 700` on existing dirs because macOS BSD `install` rejects `/dev/stdin` and fails chmod on `/tmp`; `LoadLocalConfig` rejects empty strings for `base_url` or `token`, so fail fast if unset/empty):
  ```bash
  : "${NT_LOCAL_BEARER_TOKEN:?NT_LOCAL_BEARER_TOKEN must be set and non-empty}"
  config_dir="$(dirname "$CONFIG_PATH")"
  [[ -d "$config_dir" ]] || (umask 077 && mkdir -p "$config_dir")
  (
    umask 077
    printf '{"base_url":"%s","token":"%s"}\n' "$BASE_URL" "$NT_LOCAL_BEARER_TOKEN" > "$CONFIG_PATH"
    chmod 600 "$CONFIG_PATH"
  )
  ```
- **Safe display**: run `env -u NT_BEARER_TOKEN nutritiontracker --config "$CONFIG_PATH" config show` (prints `Token: <redacted>` and ensures `NT_BEARER_TOKEN` env doesn't override the config file). Never `cat "$CONFIG_PATH"` or pass `--show-token` in scripts.
- **No tracked leaks**: never hardcode real hostnames, IPs, or bearer tokens in tracked scripts, `.env.example`, or `deploy/deploy.env.example`; read runtime values from env vars or gitignored `deploy/deploy.env` / `.env`.
- **Verification**: after writing a shell script, immediately `chmod +x <script>` and `bash -n <script>` (Go lint/test gates in `nutritiontracker-go-ops` only apply when editing Go files).

## 2. Diary Logging & Custom Units (CLI)

`diary add` takes **positional** `FOOD_ID AMOUNT UNIT` (not `--food`/`--amount`/`--unit`):

```bash
# Measured portion with custom household unit label (when food lacks serving metadata or uses custom units)
nutritiontracker --config "$NT_CONFIG" --json diary add 42 78 g \
  --meal lunch \
  --amount-method measured \
  --when "yesterday 12:30" \
  --custom-quantity 2 \
  --custom-unit-name slices

# Clear custom unit metadata on an existing entry without changing base grams
nutritiontracker --config "$NT_CONFIG" --json diary update 99 --clear-custom-unit
```

Key rules:
- `--custom-quantity` and `--custom-unit-name` must always be passed together.
- `--date` and `--when` cannot be combined. `--when` sets both local calendar date and offset `eaten_at` (`now`, `'30m ago'`, `'yesterday 12:30'`, local `HH:MM`, or ISO datetime).
- `--clear-custom-unit` sends `{"custom_quantity": null, "custom_unit_name": null}` and cannot be combined with `--custom-quantity` or `--custom-unit-name`.

## 3. CLI Flag Recipes (`query`, `events`, `stats`, `delete`)

```bash
# Generic read-only query: NEVER put ?k=v in PATH; use repeatable --param KEY=VALUE
nutritiontracker --config "$NT_CONFIG" query /events --param start=2026-08-01 --param limit=20

# Mood event: use = syntax for negative integers so pflag does not treat -2 as a shorthand flag
nutritiontracker --config "$NT_CONFIG" events add 8 \
  --when "30m ago" \
  --mood-pleasantness=-2 \
  --mood-energy=-1 \
  --mood-motivation=-1 \
  --mood-stress 3 \
  --mood-label overwhelmed:3 \
  --mood-label tired:2 \
  --mood-context work

# Daily stats: DAY is a positional argument (no --date flag)
nutritiontracker --config "$NT_CONFIG" --json stats daily yesterday

# Non-interactive delete of event type and its events: pass BOTH --cascade and --yes
nutritiontracker --config "$NT_CONFIG" events types delete 99 --cascade --yes
```

## 4. Direct HTTP REST API Contracts

- **Log diary entry**: `POST /diary/{YYYY-MM-DD}/entries`
  - Keep `local_dt` in its **original local timezone offset** (do NOT convert to UTC!).
  - Path date: `local_dt.strftime("%Y-%m-%d")` (local calendar date).
  - Body `eaten_at`: `local_dt.isoformat(timespec="seconds")` (e.g. `2026-08-15T22:30:00-07:00`, MUST include explicit UTC offset `±HH:MM` or `Z`).
  - Required fields: `food_id`, `amount`, `unit`, `meal_type` (`breakfast|lunch|dinner|snack`).
  - Optional paired custom unit fields: include both `custom_quantity` and `custom_unit_name` when provided (omit both when `None`).
  - Server validates `eaten_at`'s local date equals path `{date}`, then persists and returns `created_at` in UTC (`Z`).
- **Clear custom unit**: `PATCH /diary/entries/{entry_id}`
  - Body MUST explicitly set **both** keys to `null`: `{"custom_quantity": null, "custom_unit_name": null}`.
- **Create event**: `POST /events`
  - Body: `{"event_type_id": id, "date": local_dt.strftime("%Y-%m-%d"), "at": local_dt.strftime("%H:%M:%S"), "notes": notes}` (local wall-clock `at`, no timezone offset).
