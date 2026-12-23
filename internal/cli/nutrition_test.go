package cli

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type recordedReq struct {
	Method string
	Path   string
	Query  string
	Body   map[string]any
}

func newMockAPIServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, rec recordedReq)) (*httptest.Server, *[]recordedReq) {
	t.Helper()
	var reqs []recordedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Body != nil && r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		rec := recordedReq{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Body:   body,
		}
		reqs = append(reqs, rec)
		w.Header().Set("Content-Type", "application/json")
		handler(w, r, rec)
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

func setFixedNow(t *testing.T, fixed time.Time) {
	t.Helper()
	orig := nowFunc
	nowFunc = func() time.Time { return fixed }
	t.Cleanup(func() { nowFunc = orig })
}

func TestHealthAndJSONOutput(t *testing.T) {
	srv, _ := newMockAPIServer(t, func(w http.ResponseWriter, _ *http.Request, _ recordedReq) {
		_, _ = w.Write([]byte(`{"status":"ok","version":"0.1.0"}`))
	})

	out, _, err := runCLI(t, "", "--base-url", srv.URL, "health")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(out) != "Nutrition Tracker 0.1.0: ok" {
		t.Errorf("got %q", out)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "--json", "health")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, `"status": "ok"`) {
		t.Errorf("expected JSON output, got %q", out)
	}
}

func TestQueryAndRequestCommands(t *testing.T) {
	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/kitchen/inventory":
			_, _ = w.Write([]byte(`[{"id":1,"name":"oats"}]`))
		case r.Method == "PATCH" && r.URL.Path == "/recipes/7":
			_, _ = w.Write([]byte(`{"id":7,"name":"Dinner"}`))
		case r.Method == "POST" && r.URL.Path == "/events":
			_, _ = w.Write([]byte(`{"id":9}`))
		case r.Method == "DELETE" && r.URL.Path == "/events/9":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// query with repeated params
	out, _, err := runCLI(t, "", "--base-url", srv.URL, "query", "/kitchen/inventory", "--param", "q=oats", "-p", "status=have")
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if !strings.Contains(out, `"name": "oats"`) {
		t.Errorf("got %q", out)
	}
	if (*reqs)[0].Query != "q=oats&status=have" {
		t.Errorf("query = %q", (*reqs)[0].Query)
	}

	// query rejects embedded query string
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "query", "/events?limit=10"); err == nil || !strings.Contains(err.Error(), "use --param KEY=VALUE") {
		t.Fatalf("expected embedded query string error, got %v", err)
	}

	// request PATCH with --data
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "request", "patch", "/recipes/7", "--param", "audit=true", "--data", `{"name":"Dinner"}`)
	if err != nil {
		t.Fatalf("request PATCH failed: %v", err)
	}
	if !strings.Contains(out, `"name": "Dinner"`) {
		t.Errorf("got %q", out)
	}
	last := (*reqs)[len(*reqs)-1]
	if last.Method != "PATCH" || last.Query != "audit=true" || last.Body["name"] != "Dinner" {
		t.Errorf("unexpected PATCH req: %+v", last)
	}

	// request POST with --data-file
	tmpFile := filepath.Join(t.TempDir(), "event.json")
	_ = os.WriteFile(tmpFile, []byte(`{"event_type_id":2,"date":"2026-08-02"}`), 0o600)
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "request", "POST", "/events", "--data-file", tmpFile); err != nil {
		t.Fatalf("request --data-file failed: %v", err)
	}
	last = (*reqs)[len(*reqs)-1]
	if last.Body["date"] != "2026-08-02" {
		t.Errorf("unexpected body: %+v", last.Body)
	}

	// request POST from stdin '-'
	if _, _, err := runCLI(t, `{"event_type_id":3,"date":"2026-08-03"}`, "--base-url", srv.URL, "request", "POST", "/events", "--data-file", "-"); err != nil {
		t.Fatalf("request stdin failed: %v", err)
	}

	// request DELETE 204 returns {"status": "ok"}
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "request", "DELETE", "/events/9")
	if err != nil {
		t.Fatalf("request DELETE failed: %v", err)
	}
	if !strings.Contains(out, `"status": "ok"`) {
		t.Errorf("expected ok json on 204, got %q", out)
	}

	// request rejects non-object JSON
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "request", "POST", "/events", "--data", `[]`); err == nil || !strings.Contains(err.Error(), "must contain a JSON object") {
		t.Fatalf("expected non-object JSON error, got %v", err)
	}
}

func TestFoodsCommands(t *testing.T) {
	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/foods/search":
			_, _ = w.Write([]byte(`[{"id":12,"name":"Chicken breast","brand":null,"source":"usda_foundation","calories_kcal":165,"protein_g":31,"carbs_g":0,"fat_g":3.6}]`))
		case r.Method == "GET" && r.URL.Path == "/foods/12":
			_, _ = w.Write([]byte(`{"id":12,"name":"Chicken breast","brand":"Farm","source":"usda_foundation","calories_kcal":165,"protein_g":31,"carbs_g":0,"fat_g":3.6,"serving_quantity":112,"serving_unit":"g"}`))
		case r.Method == "GET" && r.URL.Path == "/foods/barcode/012345":
			_, _ = w.Write([]byte(`{"id":15,"name":"Oats","source":"openfoodfacts","calories_kcal":389,"protein_g":16.9,"carbs_g":66.3,"fat_g":6.9}`))
		case r.Method == "GET" && r.URL.Path == "/foods/sources":
			_, _ = w.Write([]byte(`[{"code":"usda_foundation","label":"USDA Foundation","tier":1,"food_count":12345}]`))
		case r.Method == "POST" && r.URL.Path == "/foods":
			_, _ = w.Write([]byte(`{"id":3,"name":"My oats","source":"custom"}`))
		case r.Method == "PATCH" && r.URL.Path == "/foods/3":
			_, _ = w.Write([]byte(`{"id":3,"name":"Updated oats","source":"custom"}`))
		case r.Method == "DELETE" && r.URL.Path == "/foods/3":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	out, _, err := runCLI(t, "", "--base-url", srv.URL, "foods", "search", "chicken")
	if err != nil {
		t.Fatalf("foods search failed: %v", err)
	}
	if !strings.Contains(out, "[12] Chicken breast (usda_foundation) | 165 kcal | P 31g C 0g F 3.6g / 100g") {
		t.Errorf("unexpected search output: %q", out)
	}
	if (*reqs)[0].Query != "limit=10&offset=0&q=chicken&source=all" {
		t.Errorf("query = %q", (*reqs)[0].Query)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "get", "12")
	if err != nil || !strings.Contains(out, "Serving: 112 g") || !strings.Contains(out, "Chicken breast - Farm") {
		t.Fatalf("foods get failed: out=%q err=%v", out, err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "barcode", "012345")
	if err != nil || !strings.Contains(out, "[15] Oats (openfoodfacts)") {
		t.Fatalf("foods barcode failed: out=%q err=%v", out, err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "sources")
	if err != nil || !strings.Contains(out, "usda_foundation: USDA Foundation (tier 1, 12,345 foods)") {
		t.Fatalf("foods sources failed: out=%q err=%v", out, err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "create", "--data", `{"name":"My oats","source":"custom"}`)
	if err != nil || !strings.Contains(out, `"name": "My oats"`) {
		t.Fatalf("foods create failed: out=%q err=%v", out, err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "update", "3", "--data", `{"name":"Updated oats"}`)
	if err != nil || !strings.Contains(out, `"name": "Updated oats"`) {
		t.Fatalf("foods update failed: out=%q err=%v", out, err)
	}

	// delete aborted without confirmation
	if _, _, err := runCLI(t, "n\n", "--base-url", srv.URL, "foods", "delete", "3"); err == nil {
		t.Fatal("expected abort error on 'n'")
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "foods", "delete", "3", "--yes")
	if err != nil || !strings.Contains(out, "Deleted custom food 3.") {
		t.Fatalf("foods delete failed: out=%q err=%v", out, err)
	}
}

func TestDiaryCommands(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	setFixedNow(t, time.Date(2026, 8, 10, 0, 15, 0, 0, loc))

	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/diary/"):
			_, _ = w.Write([]byte(`{"id":1,"food_name":"Sourdough bread","amount":58.5,"unit":"g","custom_quantity":1.5,"custom_unit_name":"slices","nutrients_total":{"calories_kcal":150,"protein_g":5,"carbs_g":30,"fat_g":1}}`))
		case r.Method == "GET" && r.URL.Path == "/diary/2026-08-10":
			_, _ = w.Write([]byte(`[{"id":4,"meal_type":"lunch","food_name":"Chicken breast","amount":100,"unit":"g","nutrients_total":{"calories_kcal":165,"protein_g":31,"carbs_g":0,"fat_g":3.6}}]`))
		case r.Method == "GET" && r.URL.Path == "/diary/search":
			_, _ = w.Write([]byte(`[{"id":4,"date":"2026-08-01","meal_type":"lunch","food_name":"Chicken breast","amount":100,"unit":"g","custom_quantity":4,"custom_unit_name":"ounces","nutrients_total":{"calories_kcal":165,"protein_g":31,"carbs_g":0,"fat_g":3.6}}]`))
		case r.Method == "PATCH" && r.URL.Path == "/diary/entries/5":
			_, _ = w.Write([]byte(`{"id":5}`))
		case r.Method == "DELETE" && r.URL.Path == "/diary/entries/5":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// diary add with --when across midnight + custom portion
	out, _, err := runCLI(
		t, "",
		"--base-url", srv.URL,
		"diary", "add", "12", "58.5", "g",
		"--meal", "dinner",
		"--when", "30m ago",
		"--custom-quantity", "1.5",
		"--custom-unit-name", "slices",
	)
	if err != nil {
		t.Fatalf("diary add failed: %v", err)
	}
	if !strings.Contains(out, "Logged Sourdough bread to dinner on 2026-08-09: 1.5 slices [58.5 g]") {
		t.Errorf("unexpected output: %q", out)
	}
	req0 := (*reqs)[0]
	if req0.Path != "/diary/2026-08-09/entries" {
		t.Errorf("path = %q, want /diary/2026-08-09/entries", req0.Path)
	}
	if req0.Body["eaten_at"] != "2026-08-09T23:45:00-07:00" {
		t.Errorf("eaten_at = %#v", req0.Body["eaten_at"])
	}
	if req0.Body["custom_unit_name"] != "slices" {
		t.Errorf("body = %#v", req0.Body)
	}

	// diary show
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "diary", "show")
	if err != nil || !strings.Contains(out, "2026-08-10\n[4] lunch: Chicken breast - 100 g") {
		t.Fatalf("diary show failed: out=%q err=%v", out, err)
	}

	// diary search
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "diary", "search", "chicken")
	if err != nil || !strings.Contains(out, "4 ounces [100 g]") {
		t.Fatalf("diary search failed: out=%q err=%v", out, err)
	}

	// diary update with --when and --clear-custom-unit
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "diary", "update", "5", "--when", "2h ago", "--clear-custom-unit"); err != nil {
		t.Fatalf("diary update failed: %v", err)
	}
	last := (*reqs)[len(*reqs)-1]
	if last.Body["date"] != "2026-08-09" || last.Body["eaten_at"] != "2026-08-09T22:15:00-07:00" {
		t.Errorf("unexpected diary update body: %#v", last.Body)
	}
	if v, ok := last.Body["custom_quantity"]; !ok || v != nil {
		t.Errorf("expected explicit null custom_quantity, got %#v", last.Body)
	}

	// diary delete --json
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "--json", "diary", "delete", "5", "--yes")
	if err != nil || !strings.Contains(out, `"deleted": 5`) {
		t.Fatalf("diary delete json failed: out=%q err=%v", out, err)
	}
}

func TestStatsAndWeightCommands(t *testing.T) {
	loc := time.FixedZone("PDT", -7*3600)
	setFixedNow(t, time.Date(2026, 8, 10, 12, 30, 0, 0, loc))

	srv, reqs := newMockAPIServer(t, func(w http.ResponseWriter, r *http.Request, _ recordedReq) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/stats/daily/2026-08-09":
			_, _ = w.Write([]byte(`{"entry_count":3,"total":{"calories_kcal":2100,"protein_g":150,"carbs_g":220,"fat_g":65},"activity":{"steps":10450,"source":"apple_health"}}`))
		case r.Method == "GET" && r.URL.Path == "/stats/range":
			_, _ = w.Write([]byte(`[{"date":"2026-08-08","entry_count":2,"total":{"calories_kcal":1900,"protein_g":140,"carbs_g":200,"fat_g":60}}]`))
		case r.Method == "POST" && r.URL.Path == "/weight":
			_, _ = w.Write([]byte(`{"id":7,"date":"2026-08-02","weight_kg":81.6466}`))
		case r.Method == "PATCH" && r.URL.Path == "/weight/7":
			_, _ = w.Write([]byte(`{"id":7,"weight_kg":80.0}`))
		case r.Method == "GET" && r.URL.Path == "/weight":
			_, _ = w.Write([]byte(`[{"id":7,"date":"2026-08-02","weight_kg":81.6466,"notes":"morning"}]`))
		case r.Method == "DELETE" && r.URL.Path == "/weight/7":
			w.WriteHeader(http.StatusNoContent)
		}
	})

	// stats daily yesterday
	out, _, err := runCLI(t, "", "--base-url", srv.URL, "stats", "daily", "yesterday")
	if err != nil {
		t.Fatalf("stats daily failed: %v", err)
	}
	if !strings.Contains(out, "2026-08-09: 3 entries | 2,100 kcal | P 150g C 220g F 65g") ||
		!strings.Contains(out, "Activity: 10,450 steps (apple_health)") {
		t.Errorf("unexpected stats daily output: %q", out)
	}

	// stats range reversed rejected without API call
	beforeCount := len(*reqs)
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "stats", "range", "2026-08-03", "2026-08-02"); err == nil || !strings.Contains(err.Error(), "START must not be after END") {
		t.Fatalf("expected reversed range error, got %v", err)
	}
	if len(*reqs) != beforeCount {
		t.Fatal("reversed range should not call API")
	}

	// stats range valid
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "stats", "range", "2026-08-08", "2026-08-09")
	if err != nil || !strings.Contains(out, "2026-08-08: 2 entries") {
		t.Fatalf("stats range failed: out=%q err=%v", out, err)
	}

	// weight add in lb converts to kg
	out, _, err = runCLI(t, "", "--base-url", srv.URL, "weight", "add", "180", "--unit", "lb", "--date", "2026-08-02")
	if err != nil {
		t.Fatalf("weight add failed: %v", err)
	}
	if !strings.Contains(out, "Logged 81.6 kg for 2026-08-02 (entry 7).") {
		t.Errorf("unexpected weight add output: %q", out)
	}
	last := (*reqs)[len(*reqs)-1]
	gotKG, _ := last.Body["weight_kg"].(float64)
	if math.Abs(gotKG-(180.0/PoundsPerKilogram)) > 1e-6 {
		t.Errorf("weight_kg = %v, want %v", gotKG, 180.0/PoundsPerKilogram)
	}

	// weight list requires both bounds
	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "weight", "list", "--start", "2026-08-01"); err == nil || !strings.Contains(err.Error(), "--start and --end must be used together") {
		t.Fatalf("expected range bound error, got %v", err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "weight", "list", "--date", "2026-08-02")
	if err != nil || !strings.Contains(out, "[7] 2026-08-02: 81.6 kg - morning") {
		t.Fatalf("weight list failed: out=%q err=%v", out, err)
	}

	if _, _, err := runCLI(t, "", "--base-url", srv.URL, "weight", "update", "7", "--kg", "80"); err != nil {
		t.Fatalf("weight update failed: %v", err)
	}

	out, _, err = runCLI(t, "", "--base-url", srv.URL, "weight", "delete", "7", "--yes")
	if err != nil || !strings.Contains(out, "Deleted weight entry 7.") {
		t.Fatalf("weight delete failed: out=%q err=%v", out, err)
	}
}
