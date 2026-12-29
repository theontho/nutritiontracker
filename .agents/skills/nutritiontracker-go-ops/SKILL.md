---
name: nutritiontracker-go-ops
description: Go development, strict golangci-lint v2 rules, nutrient null-vs-zero and net-carbs aggregation semantics, and Go binary import/db maintenance commands for nutritiontracker.
---

# Nutrition Tracker Go Development & Operations

Use this skill when editing Go code, implementing nutrient/snapshot calculations, or writing catalog import and database maintenance scripts.

## 1. Go Binary Import & DB Maintenance Commands

All data import and database maintenance tasks run through the Go `nutritiontracker` binary (never legacy Python `scripts.*`, `pip`, or `alembic`):

```bash
# Open Food Facts (JSONL, JSONL.GZ, or Parquet — native Go parquet-go reader)
nutritiontracker import off "$OFF_PARQUET" --country en:united-states --db "$DB_PATH"

# USDA FoodData Central (FNDDS / Foundation / SR Legacy / Branded)
nutritiontracker import usda "$USDA_JSON" [--csv-dir "$CSV_DIR"] [--source usda_fndds] --db "$DB_PATH"

# Other datasets
nutritiontracker import <cronometer|cofid|afcd|cnf|frida> <path> --db "$DB_PATH"

# Database maintenance
nutritiontracker db recompute-snapshots --db "$DB_PATH"
nutritiontracker db migrate-personal-data "$SOURCE_DB" "$TARGET_DB"
nutritiontracker db merge-nutrients <target-food-id> <reference-food-id> --db "$DB_PATH"
nutritiontracker db repoint-diary-entry <entry-id> <new-food-id> --db "$DB_PATH"
nutritiontracker db rebuild --output "$OUT_DB" [dataset flags...]
```

When writing shell scripts that should work both with `nutritiontracker` on `PATH` and in a source checkout:
- Prefer `NUTRITIONTRACKER_BIN="${NUTRITIONTRACKER_BIN:-$(command -v nutritiontracker || echo ./build/nutritiontracker)}"` (or direct `nutritiontracker` when expected on `PATH`).

## 2. Strict Go Lint & Verification Checklist

Always format and run the full Go quality gate before finishing any Go change:

```bash
gofmt -s -w . && make check    # go vet ./... && golangci-lint run ./... && go test -race ./...
```

Common `.golangci.yml` v2 pitfalls to avoid:
1. **`noctx`**: always use `http.NewRequestWithContext(ctx, ...)` and `db.QueryContext(ctx, ...)` / `db.QueryRowContext(ctx, ...)`.
2. **`bodyclose` + `errcheck`**: close bodies/rows cleanly:
   ```go
   defer func() { _ = resp.Body.Close() }()
   defer func() { _ = rows.Close() }()
   ```
   Always check `if err := rows.Err(); err != nil { return ..., err }`.
3. **`errorlint`**: compare errors with `errors.Is(err, sql.ErrNoRows)` and unwrap with `errors.As`.
4. **`gosec` (G704)**: when calling `client.Do(req)` on a caller-supplied URL, add `// #nosec G704 -- URL is explicitly configured by the caller` if needed so `gosec` passes cleanly.
5. **`errcheck` on type assertions**: always use the two-value form `v, ok := x.(T)`.
6. **`gofmt` / `goimports`**: group stdlib imports separately from local/third-party imports.

## 3. Nutrient Aggregation (`null` vs `0`) & Net Carbs Contract

Matches `internal/service/nutrients.go` and `internal/provider/maintenance.go`:

- **`null` (`nil`) vs `0.0`**:
  - `nil` = unmeasured/unknown.
  - `0.0` = measured zero.
- **Empty day (`len(entries) == 0`)**:
  - Return a non-nil pointer to `0.0` for every nutrient field.
- **Non-empty day (`len(entries) > 0`)**:
  - For each nutrient field, sum all non-nil effective values across entries.
  - If at least one entry had a non-nil value, set the total to `Round2(sum)` (`math.Round(sum*100) / 100`).
  - If **all** entries had `nil` for that field, leave the total as `nil` (do NOT coerce to `0.0`).
  - Measured `0.0` + `nil` has `count == 1`, so the total is non-nil `0.0`.
- **Effective `net_carbs_g` per entry**:
  - If the entry provides an explicit non-nil `net_carbs_g`, use that value directly.
  - Otherwise, if the entry provides a non-nil `carbs_g`, derive:
    ```go
    net := carbs - fiber - sugarAlcohol - allulose // missing deductions treated as 0
    if net < 0 {
        net = 0
    }
    ```
  - Otherwise (`carbs_g` is also `nil`), `net_carbs_g` is absent (`nil`) for that entry.
