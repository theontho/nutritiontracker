package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestParseSet(t *testing.T) {
	got, err := ParseSet("135x8")
	if err != nil || got["weight"] != float64(135) || got["weight_unit"] != "lb" || got["reps"] != float64(8) {
		t.Fatalf("ParseSet(135x8) = (%#v, %v)", got, err)
	}

	got, err = ParseSet("60kgx5")
	if err != nil || got["weight"] != float64(60) || got["weight_unit"] != "kg" || got["reps"] != float64(5) {
		t.Fatalf("ParseSet(60kgx5) = (%#v, %v)", got, err)
	}

	got, err = ParseSet("bwx12")
	if err != nil || got["set_type"] != "bodyweight" || got["reps"] != float64(12) {
		t.Fatalf("ParseSet(bwx12) = (%#v, %v)", got, err)
	}

	got, err = ParseSet("60s")
	if err != nil || got["duration_seconds"] != 60 || got["reps"] != nil {
		t.Fatalf("ParseSet(60s) = (%#v, %v)", got, err)
	}

	got, err = ParseSet("plank 90s")
	if err != nil || got["duration_seconds"] != 90 {
		t.Fatalf("ParseSet(plank 90s) = (%#v, %v)", got, err)
	}

	if _, err := ParseSet("invalid"); err == nil {
		t.Fatal("expected error for invalid set shorthand")
	}
}

func TestExercisesAndWorkoutCommands(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	setFixedNow(t, time.Date(2026, 8, 10, 10, 0, 0, 0, loc))

	// Missing WT_BASE_URL fails cleanly
	t.Setenv("WT_BASE_URL", "")
	t.Setenv("WT_BEARER_TOKEN", "")
	if _, _, err := runCLI(t, "", "exercises", "search", "bench"); err == nil || !strings.Contains(err.Error(), "WT_BASE_URL is not set") {
		t.Fatalf("expected missing WT_BASE_URL error, got %v", err)
	}

	var gotAuth string
	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == "GET" && r.URL.Path == "/exercises/search":
			_, _ = w.Write([]byte(`[{"id":42,"name":"Bench Press","equipment":"barbell","primary_muscles":["chest","triceps"]}]`))
		case r.Method == "POST" && r.URL.Path == "/workouts/sessions":
			_, _ = w.Write([]byte(`{"id":2,"date":"2026-08-09"}`))
		case r.Method == "GET" && r.URL.Path == "/workouts/sessions":
			_, _ = w.Write([]byte(`[{"id":2,"date":"2026-08-10","title":"Upper","ended_at":null}]`))
		case r.Method == "POST" && r.URL.Path == "/workouts/sessions/2/sets":
			_, _ = w.Write([]byte(`{"id":10,"weight":80,"weight_unit":"kg","reps":5}`))
		case r.Method == "POST" && r.URL.Path == "/workouts/sessions/2/sets/bulk":
			_, _ = w.Write([]byte(`[{"id":11},{"id":12}]`))
		case r.Method == "GET" && r.URL.Path == "/workouts/recent":
			_, _ = w.Write([]byte(`{"sessions":[{"date":"2026-08-08","top_set":{"weight":185,"weight_unit":"lb","reps":5},"volume":4500}]}`))
		case r.Method == "GET" && r.URL.Path == "/workouts/progress":
			_, _ = w.Write([]byte(`{"best_e1rm":215.5,"session_count":4,"sessions":[{"date":"2026-08-08","estimated_1rm":215.5,"volume":4500}]}`))
		case r.Method == "POST" && r.URL.Path == "/workouts/sessions/2/close":
			_, _ = w.Write([]byte(`{"id":2,"ended_at":"2026-08-10T11:00:00Z"}`))
		}
	})

	t.Setenv("WT_BASE_URL", srv.URL)
	t.Setenv("WT_BEARER_TOKEN", "wt-secret")

	// exercises search
	out, _, err := runCLI(t, "", "exercises", "search", "bench")
	if err != nil {
		t.Fatalf("exercises search failed: %v", err)
	}
	if gotAuth != "Bearer wt-secret" {
		t.Errorf("WT auth = %q, want Bearer wt-secret", gotAuth)
	}
	if !strings.Contains(out, "[42] Bench Press  (barbell)  — chest, triceps") {
		t.Errorf("unexpected exercises search output: %q", out)
	}

	// workout start with relative date
	out, _, err = runCLI(t, "", "workout", "start", "--date", "yesterday")
	if err != nil || !strings.Contains(out, "Session 2 started — 2026-08-09") {
		t.Fatalf("workout start failed: out=%q err=%v", out, err)
	}
	last := (*reqs)[len(*reqs)-1]
	if last.Body["date"] != "2026-08-09" {
		t.Errorf("expected date 2026-08-09, got %#v", last.Body)
	}

	// workout today (text and --agent)
	out, _, err = runCLI(t, "", "workout", "today")
	if err != nil || !strings.Contains(out, "[2] Upper (open)") {
		t.Fatalf("workout today failed: out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "", "workout", "today", "--agent")
	if err != nil || !strings.Contains(out, `"title": "Upper"`) {
		t.Fatalf("workout today --agent failed: out=%q err=%v", out, err)
	}

	// workout add-set auto-resolving open session + --kg
	out, _, err = runCLI(t, "", "workout", "add-set", "--exercise", "bench", "--weight", "80", "--kg", "--reps", "5")
	if err != nil || !strings.Contains(out, "Set logged: Bench Press 80 kg x 5") {
		t.Fatalf("workout add-set failed: out=%q err=%v", out, err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["weight_unit"] != "kg" || last.Body["exercise_template_id"] != float64(42) {
		t.Errorf("unexpected add-set body: %#v", last.Body)
	}

	// workout add-bulk
	out, _, err = runCLI(t, "", "workout", "add-bulk", "--exercise", "bench", "135x8,60kgx5")
	if err != nil || !strings.Contains(out, "Logged 2 sets for bench") {
		t.Fatalf("workout add-bulk failed: out=%q err=%v", out, err)
	}

	// workout recent
	out, _, err = runCLI(t, "", "workout", "recent", "--exercise", "bench")
	if err != nil || !strings.Contains(out, "2026-08-08 — top: 185lb x 5 — vol: 4500") {
		t.Fatalf("workout recent failed: out=%q err=%v", out, err)
	}

	// workout progress
	out, _, err = runCLI(t, "", "workout", "progress", "--exercise", "bench")
	if err != nil || !strings.Contains(out, "Best e1RM: 215.5 lb  Sessions: 4") {
		t.Fatalf("workout progress failed: out=%q err=%v", out, err)
	}

	// workout close
	out, _, err = runCLI(t, "", "workout", "close", "--notes", "Felt strong", "--energy", "8")
	if err != nil || !strings.Contains(out, "Session 2 closed at 2026-08-10T11:00:00Z") || !strings.Contains(out, "Notes: Felt strong") {
		t.Fatalf("workout close failed: out=%q err=%v", out, err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["energy_score"] != float64(8) || last.Body["notes"] != "Felt strong" {
		t.Errorf("unexpected close body: %#v", last.Body)
	}
}
