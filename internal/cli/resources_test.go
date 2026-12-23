package cli

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestActivityJournalRecipesCommands(t *testing.T) {
	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/activity/daily/2026-08-02":
			_, _ = w.Write([]byte(`{"date":"2026-08-02","steps":8421,"source":"apple_health","anomaly_flag":true}`))
		case r.Method == "GET" && r.URL.Path == "/activity/range":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == "POST" && r.URL.Path == "/imports/activity/steps":
			_, _ = w.Write([]byte(`{"date":"2026-08-02","steps":1200}`))
		case r.Method == "POST" && r.URL.Path == "/journal":
			_, _ = w.Write([]byte(`{"id":4,"date":"2026-08-02","body":"Good day"}`))
		case r.Method == "GET" && r.URL.Path == "/journal/2026-08-02":
			_, _ = w.Write([]byte(`[{"id":4,"date":"2026-08-02","body":"Good day"}]`))
		case r.Method == "GET" && r.URL.Path == "/journal":
			_, _ = w.Write([]byte(`[{"id":4,"date":"2026-08-02","body":"Good day"}]`))
		case r.Method == "PATCH" && r.URL.Path == "/journal/4":
			_, _ = w.Write([]byte(`{"id":4,"body":"Updated"}`))
		case r.Method == "DELETE" && r.URL.Path == "/journal/4":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "GET" && r.URL.Path == "/recipes":
			_, _ = w.Write([]byte(`[{"id":1,"name":"Chili","servings":4,"total_weight_g":1200}]`))
		case r.Method == "GET" && r.URL.Path == "/recipes/1":
			_, _ = w.Write([]byte(`{"id":1,"name":"Chili"}`))
		case r.Method == "POST" && r.URL.Path == "/recipes":
			_, _ = w.Write([]byte(`{"id":2,"name":"Soup"}`))
		case r.Method == "PATCH" && r.URL.Path == "/recipes/2":
			_, _ = w.Write([]byte(`{"id":2,"name":"Hot Soup"}`))
		case r.Method == "DELETE" && r.URL.Path == "/recipes/2":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// activity daily + range + import-steps
	out, _, err := runCLI(t, "", "--base-url", srv.URL, "activity", "daily", "2026-08-02")
	if err != nil || !strings.Contains(out, "2026-08-02: 8,421 steps (apple_health) [anomaly]") {
		t.Fatalf("activity daily failed: out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "activity", "range", "2026-08-01", "2026-08-02")
	if err != nil || !strings.Contains(out, "No activity in this date range.") {
		t.Fatalf("activity range failed: out=%q err=%v", out, err)
	}
	_, _, err = runCLI(
		t, "",
		"--base-url", srv.URL,
		"activity", "import-steps",
		"--source", "apple_health",
		"--observed-at", "2026-08-02T12:00:00-07:00",
		"--period-start", "2026-08-02T00:00:00-07:00",
		"--period-end", "2026-08-02T12:00:00-07:00",
		"--steps", "1200",
		"--timezone", "America/Los_Angeles",
	)
	if err != nil {
		t.Fatalf("import-steps failed: %v", err)
	}
	last := (*reqs)[len(*reqs)-1]
	if last.Body["steps_total_today"] != float64(1200) || last.Body["timezone"] != "America/Los_Angeles" {
		t.Errorf("unexpected import-steps body: %#v", last.Body)
	}

	// journal CRUD
	_, _, err = runCLI(t, "", "--base-url", srv.URL, "journal", "add", "Good day", "--date", "2026-08-02", "--tag", "training", "--mood", "8")
	if err != nil {
		t.Fatalf("journal add failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["mood_score"] != float64(8) || last.Body["body"] != "Good day" {
		t.Errorf("unexpected journal body: %#v", last.Body)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "journal", "get", "2026-08-02")
	if err != nil || !strings.Contains(out, "[4] 2026-08-02: Good day") {
		t.Fatalf("journal get failed: out=%q err=%v", out, err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "journal", "range", "2026-08-01", "2026-08-02"); err != nil {
		t.Fatalf("journal range failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "journal", "update", "4", "--data", `{"body":"Updated"}`); err != nil {
		t.Fatalf("journal update failed: %v", err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "journal", "delete", "4", "--yes")
	if err != nil || !strings.Contains(out, "Deleted journal entry 4.") {
		t.Fatalf("journal delete failed: out=%q err=%v", out, err)
	}

	// recipes CRUD
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "recipes", "list")
	if err != nil || !strings.Contains(out, "[1] Chili - 4 servings, 1,200g") {
		t.Fatalf("recipes list failed: out=%q err=%v", out, err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "recipes", "get", "1"); err != nil {
		t.Fatalf("recipes get failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "recipes", "create", "--data", `{"name":"Soup"}`); err != nil {
		t.Fatalf("recipes create failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "recipes", "update", "2", "--data", `{"name":"Hot Soup"}`); err != nil {
		t.Fatalf("recipes update failed: %v", err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "recipes", "delete", "2", "--yes")
	if err != nil || !strings.Contains(out, "Deleted recipe 2.") {
		t.Fatalf("recipes delete failed: out=%q err=%v", out, err)
	}
}

func TestEventsAndMoodCommands(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	setFixedNow(t, time.Date(2026, 8, 10, 0, 15, 0, 0, loc))

	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/events/types":
			_, _ = w.Write([]byte(`[{"id":4,"name":"Mood","unit":null,"is_private":true}]`))
		case r.Method == "POST" && r.URL.Path == "/events/types":
			_, _ = w.Write([]byte(`{"id":4,"name":"Mood","measurement_kind":"mood"}`))
		case r.Method == "DELETE" && r.URL.Path == "/events/types/4":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "POST" && r.URL.Path == "/events":
			_, _ = w.Write([]byte(`{"id":8}`))
		case r.Method == "GET" && r.URL.Path == "/events":
			_, _ = w.Write([]byte(`[{"id":8,"date":"2026-08-07","at":"09:00:00","event_type_name":"Water","value":500,"unit":"ml"}]`))
		case r.Method == "GET" && r.URL.Path == "/events/summary":
			_, _ = w.Write([]byte(`[{"event_type_name":"Water","count":3,"total_value":1500,"unit":"ml"}]`))
		case r.Method == "DELETE" && r.URL.Path == "/events/8":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// event types list & create & delete --cascade
	out, _, err := runCLI(t, "", "--base-url", srv.URL, "events", "types", "list")
	if err != nil || !strings.Contains(out, "[4] Mood [private]") {
		t.Fatalf("events types list failed: out=%q err=%v", out, err)
	}
	_, _, err = runCLI(t, "", "--base-url", srv.URL, "events", "types", "create", "Mood", "--measurement-kind", "mood")
	if err != nil {
		t.Fatalf("events types create failed: %v", err)
	}
	last := (*reqs)[len(*reqs)-1]
	if last.Body["measurement_kind"] != "mood" || last.Body["is_private"] != false {
		t.Errorf("unexpected create type body: %#v", last.Body)
	}
	_, _, err = runCLI(t, "", "--base-url", srv.URL, "events", "types", "delete", "4", "--cascade", "--yes")
	if err != nil {
		t.Fatalf("events types delete failed: %v", err)
	}
	if (*reqs)[len(*reqs)-1].Query != "cascade=true" {
		t.Errorf("expected cascade=true, got %q", (*reqs)[len(*reqs)-1].Query)
	}

	// events add with mood v2 payload (including negative pleasantness)
	_, _, err = runCLI(
		t, "",
		"--base-url", srv.URL,
		"events", "add", "4",
		"--date", "2026-08-07",
		"--mood-pleasantness", "-2",
		"--mood-energy", "1",
		"--mood-label", "overwhelmed:3",
		"--mood-label", "tired",
		"--mood-capture-mode", "scheduled",
		"--mood-stress", "3",
		"--mood-context", "work",
		"--mood-regulation", "reappraisal",
	)
	if err != nil {
		t.Fatalf("events add mood failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if _, hasAt := last.Body["at"]; hasAt {
		t.Errorf("explicit --date should not synthesize 'at': %#v", last.Body)
	}
	mood := asMap(last.Body["mood"])
	if asInt(mood, "version") != 2 || asInt(mood, "pleasantness") != -2 || asInt(mood, "energy") != 1 || asString(mood, "capture_mode") != "scheduled" {
		t.Errorf("unexpected mood object: %#v", mood)
	}
	labels, _ := asSlice(mood["labels"])
	if len(labels) != 2 || asString(asMap(labels[0]), "category") != "overwhelmed" || asInt(asMap(labels[0]), "intensity") != 3 || asInt(asMap(labels[1]), "intensity") != 2 {
		t.Errorf("unexpected mood labels: %#v", labels)
	}

	// events add default atomic local date and time
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "events", "add", "2"); err != nil {
		t.Fatalf("events add default failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["date"] != "2026-08-10" || last.Body["at"] != "00:15:00" {
		t.Errorf("expected atomic local now, got %#v", last.Body)
	}

	// events add --when across midnight
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "events", "add", "2", "--when", "30m ago"); err != nil {
		t.Fatalf("events add --when failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["date"] != "2026-08-09" || last.Body["at"] != "23:45:00" {
		t.Errorf("expected midnight rollover, got %#v", last.Body)
	}

	// events add preserves zero value
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "events", "add", "2", "--date", "2026-08-02", "--value", "0", "--unit", "minutes"); err != nil {
		t.Fatalf("events add zero value failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if val, ok := last.Body["value"]; !ok || val != float64(0) {
		t.Errorf("expected preserved 0 value, got %#v", last.Body)
	}

	// mood details without dimensions rejected
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "events", "add", "4", "--mood-label", "calm"); err == nil || !strings.Contains(err.Error(), "mood detail options require") {
		t.Fatalf("expected mood detail error, got %v", err)
	}

	// events list & summary
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "events", "list")
	if err != nil || !strings.Contains(out, "[8] 2026-08-07 09:00:00: Water - 500 ml") {
		t.Fatalf("events list failed: out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "events", "summary")
	if err != nil || !strings.Contains(out, "Water: 3 events, total 1,500 ml") {
		t.Fatalf("events summary failed: out=%q err=%v", out, err)
	}
}

func TestKitchenAndUsersCommands(t *testing.T) {
	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/kitchen/inventory":
			_, _ = w.Write([]byte(`[{"id":1,"display_name":"Oats","status":"have","location":"pantry"}]`))
		case r.Method == "POST" && r.URL.Path == "/kitchen/inventory":
			_, _ = w.Write([]byte(`{"id":2,"display_name":"Milk","status":"have"}`))
		case r.Method == "DELETE" && r.URL.Path == "/kitchen/inventory/2":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "GET" && r.URL.Path == "/kitchen/meals":
			_, _ = w.Write([]byte(`[{"id":3,"name":"Oatmeal","favorite_score":9.5,"times_made":12}]`))
		case r.Method == "POST" && r.URL.Path == "/kitchen/meals/3/made":
			_, _ = w.Write([]byte(`{"id":3,"times_made":13}`))
		case r.Method == "POST" && r.URL.Path == "/kitchen/matches":
			_, _ = w.Write([]byte(`[{"meal_id":3,"meal_name":"Oatmeal","score":0.85,"missing_required_ingredients":["berries"]}]`))
		case r.Method == "GET" && r.URL.Path == "/kitchen/shopping-list":
			_, _ = w.Write([]byte(`[{"id":5,"checked":false,"display_name":"Berries","source":"manual"}]`))
		case r.Method == "POST" && r.URL.Path == "/kitchen/shopping-list":
			_, _ = w.Write([]byte(`{"id":6,"display_name":"Eggs"}`))
		case r.Method == "POST" && r.URL.Path == "/kitchen/shopping-list/generate":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == "PATCH" && r.URL.Path == "/kitchen/shopping-list/5":
			_, _ = w.Write([]byte(`{"id":5,"checked":true}`))
		case r.Method == "GET" && r.URL.Path == "/users/me":
			_, _ = w.Write([]byte(`{"id":1,"name":"owner"}`))
		case r.Method == "GET" && r.URL.Path == "/users":
			_, _ = w.Write([]byte(`[{"id":1,"name":"owner"},{"id":2,"name":"Alex"}]`))
		case r.Method == "POST" && r.URL.Path == "/users":
			_, _ = w.Write([]byte(`{"id":2,"name":"Alex","token":"new-token"}`))
		case r.Method == "POST" && r.URL.Path == "/users/2/token":
			_, _ = w.Write([]byte(`{"id":2,"token":"rotated-token"}`))
		}
	})

	// kitchen inventory
	out, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "inventory", "list", "--search", "oats", "--status", "have")
	if err != nil || !strings.Contains(out, "[1] Oats - have (pantry)") {
		t.Fatalf("inventory list failed: out=%q err=%v", out, err)
	}
	if (*reqs)[0].Query != "q=oats&status=have" {
		t.Errorf("query = %q", (*reqs)[0].Query)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "inventory", "add", "Milk", "--location", "fridge"); err != nil {
		t.Fatalf("inventory add failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "inventory", "delete", "2", "--yes"); err != nil {
		t.Fatalf("inventory delete failed: %v", err)
	}

	// kitchen meals & matches
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "kitchen", "meals", "list")
	if err != nil || !strings.Contains(out, "[3] Oatmeal - score 9.5, made 12 times") {
		t.Fatalf("meals list failed: out=%q err=%v", out, err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "meals", "made", "3"); err != nil {
		t.Fatalf("meals made failed: %v", err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "kitchen", "matches", "--effort", "low")
	if err != nil || !strings.Contains(out, "[3] Oatmeal - score 0.85; missing: berries") {
		t.Fatalf("kitchen matches failed: out=%q err=%v", out, err)
	}

	// kitchen shopping
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "kitchen", "shopping", "list", "--unchecked")
	if err != nil || !strings.Contains(out, "[5] [ ] Berries (manual)") {
		t.Fatalf("shopping list failed: out=%q err=%v", out, err)
	}
	if (*reqs)[len(*reqs)-1].Query != "checked=false" {
		t.Errorf("expected checked=false, got %q", (*reqs)[len(*reqs)-1].Query)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "shopping", "add", "Eggs", "--meal-id", "3"); err != nil {
		t.Fatalf("shopping add failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "shopping", "generate", "3", "8"); err != nil {
		t.Fatalf("shopping generate failed: %v", err)
	}
	last := (*reqs)[len(*reqs)-1]
	ids, _ := asSlice(last.Body["meal_ids"])
	if len(ids) != 2 || ids[0] != float64(3) || ids[1] != float64(8) {
		t.Errorf("unexpected meal_ids: %#v", last.Body)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "shopping", "check", "5"); err != nil {
		t.Fatalf("shopping check failed: %v", err)
	}
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "kitchen", "shopping", "uncheck", "5"); err != nil {
		t.Fatalf("shopping uncheck failed: %v", err)
	}

	// users
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "users", "me")
	if err != nil || !strings.Contains(out, `"name": "owner"`) {
		t.Fatalf("users me failed: out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "users", "list")
	if err != nil || !strings.Contains(out, "[2] Alex") {
		t.Fatalf("users list failed: out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "users", "create", "Alex")
	if err != nil || !strings.Contains(out, `"token": "new-token"`) {
		t.Fatalf("users create failed: out=%q err=%v", out, err)
	}
	if _, _, err := runCLI(t, "n\n", "--base-url", srv.URL, "users", "rotate-token", "2"); err == nil {
		t.Fatal("expected abort error when declining rotate-token")
	}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "users", "rotate-token", "2", "--yes")
	if err != nil || !strings.Contains(out, `"token": "rotated-token"`) {
		t.Fatalf("users rotate-token failed: out=%q err=%v", out, err)
	}
}
