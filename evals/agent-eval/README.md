# Nutrition Tracker Agent Eval Suite

Reproducible evaluation harness turning recurring real-world agent failures in `nutritiontracker` into deterministic, isolated sandbox benchmarks driven by `agy`.

## Quick Start

```bash
# Run the full suite (default model: gemini-4-carbon-high, 4 parallel workers)
python3 evals/agent-eval/run_eval.py --tag baseline

# Run specific cases only
python3 evals/agent-eval/run_eval.py --tag debug --cases go-strict-golangci-lint,cli-flags-mood-query-delete

# Keep temp sandboxes for inspection
python3 evals/agent-eval/run_eval.py --tag debug --keep-tmp

# Compare two saved runs
python3 evals/agent-eval/run_eval.py --compare baseline final
```

## Layout

- `config.json` — editable paths to `AGENTS.md`, `.agents/skills/`, shared repo files, binary build target, default model, concurrency, and optional `system_overlay.md`.
- `cases.json` — structured failure cases (`id`, `title`, `history_pattern`, `prompt`, `repo_files`, `fixture_files`, `checks`).
- `run_eval.py` — stdlib-only, strongly typed Python 3.10+ runner that builds isolated `git init` sandboxes per case, invokes `agy -p ... --output-format json`, grades outputs/behaviors/transcripts deterministically, writes `results/<tag>.json`, and cleans up temp directories.
- `results/` — saved JSON run summaries (`baseline.json`, `final.json`, etc.).

## Workflow for Improving Agent Tooling

1. Run `--tag baseline` before changing `AGENTS.md`, `.agents/skills/`, or repo docs/scripts.
2. Inspect failing checks in the printed scoreboard and `results/<tag>.json`.
3. Improve generalizable repo guidance (`AGENTS.md`, `.agents/skills/*/SKILL.md`, `README.md`, scripts/lints) — never hardcode eval answers.
4. Re-run `--tag iter1` (then `--tag final`) and compare with `--compare baseline final`.
