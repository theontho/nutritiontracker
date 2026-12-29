package api

import (
	"encoding/json"
	"net/http"
)

const swaggerUIHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Nutrition Tracker — API Docs</title>
  <link rel="icon" href="/favicon.svg" type="image/svg+xml">
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
  <style>
    body { margin: 0; background: #fafafa; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.ui = SwaggerUIBundle({
      url: '/openapi.json',
      dom_id: '#swagger-ui',
      deepLinking: true,
      presets: [SwaggerUIBundle.presets.apis, SwaggerUIBundle.SwaggerUIStandalonePreset],
      layout: 'BaseLayout'
    });
  </script>
</body>
</html>
`

const redocHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Nutrition Tracker — ReDoc</title>
  <link rel="icon" href="/favicon.svg" type="image/svg+xml">
  <style>body { margin: 0; padding: 0; }</style>
</head>
<body>
  <redoc spec-url="/openapi.json"></redoc>
  <script src="https://cdn.jsdelivr.net/npm/redoc@2/bundles/redoc.standalone.js"></script>
</body>
</html>
`

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(swaggerUIHTML))
	}
}

func (s *Server) handleRedoc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(redocHTML))
	}
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	spec := buildOpenAPISpec(s.Settings.APIVersion)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(spec)
}

type oaMap = map[string]any

func oaParam(name, in, typ, desc string, required bool) oaMap {
	return oaMap{
		"name":        name,
		"in":          in,
		"required":    required,
		"description": desc,
		"schema":      oaMap{"type": typ},
	}
}

func oaOp(tag, summary string, params []oaMap, hasBody bool, status string, secured bool) oaMap {
	op := oaMap{
		"tags":    []string{tag},
		"summary": summary,
		"responses": oaMap{
			status: oaMap{"description": "Successful Response"},
		},
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if hasBody {
		op["requestBody"] = oaMap{
			"required": true,
			"content": oaMap{
				"application/json": oaMap{
					"schema": oaMap{"type": "object"},
				},
			},
		}
	}
	if secured {
		op["security"] = []oaMap{{"HTTPBearer": []string{}}}
	}
	return op
}

func buildOpenAPISpec(version string) oaMap {
	return oaMap{
		"openapi": "3.1.0",
		"info": oaMap{
			"title":   "Nutrition Tracker",
			"version": version,
			"description": "Open-source REST API for nutrition tracking.\n\n" +
				"Designed to be called by AI agents to log and query nutrition data.\n\n" +
				"**Data sources:** Pre-loaded USDA FoodData Central, OpenFoodFacts, CoFID, AFCD, CNF, Frida, and Cronometer exports.\n\n" +
				"**Key endpoints:**\n" +
				"- `/foods/search` — search 900k+ foods by name with prefix matching\n" +
				"- `/foods/barcode/{barcode}` — look up by EAN/UPC barcode\n" +
				"- `/diary/{date}/entries` — log what you ate\n" +
				"- `/stats/daily/{date}` — get today's nutrition totals\n" +
				"- `/weight` — track body weight\n" +
				"- `/recipes` — build recipes with auto-computed nutrition math\n" +
				"- `/events` — track custom events and structured mood entries\n" +
				"- `/kitchen` — inventory, favorite meals, matching, and shopping lists",
		},
		"components": oaMap{
			"securitySchemes": oaMap{
				"HTTPBearer": oaMap{
					"type":   "http",
					"scheme": "bearer",
				},
			},
		},
		"paths": oaMap{
			"/health": oaMap{
				"get": oaOp("health", "Service health check", nil, false, "200", false),
			},
			"/foods/search": oaMap{
				"get": oaOp("foods", "Search foods", []oaMap{
					oaParam("q", "query", "string", "Search query (supports prefix matching)", true),
					oaParam("source", "query", "string", "Source filter (all, usda, cronometer, or source code)", false),
					oaParam("limit", "query", "integer", "Max results (default 20)", false),
					oaParam("offset", "query", "integer", "Result offset (default 0)", false),
				}, false, "200", true),
			},
			"/foods/sources": oaMap{
				"get": oaOp("foods", "List food data sources", nil, false, "200", true),
			},
			"/foods/barcode/{barcode}": oaMap{
				"get": oaOp("foods", "Look up food by barcode", []oaMap{
					oaParam("barcode", "path", "string", "EAN or UPC barcode", true),
				}, false, "200", true),
			},
			"/foods/{food_id}": oaMap{
				"get": oaOp("foods", "Get food by ID", []oaMap{
					oaParam("food_id", "path", "integer", "Food ID", true),
				}, false, "200", true),
				"patch": oaOp("foods", "Update custom food", []oaMap{
					oaParam("food_id", "path", "integer", "Food ID", true),
				}, true, "200", true),
				"delete": oaOp("foods", "Delete custom food", []oaMap{
					oaParam("food_id", "path", "integer", "Food ID", true),
				}, false, "204", true),
			},
			"/foods": oaMap{
				"post": oaOp("foods", "Create custom food", nil, true, "201", true),
			},
			"/diary/search": oaMap{
				"get": oaOp("diary", "Search diary entries by food name", []oaMap{
					oaParam("q", "query", "string", "Case-insensitive food name substring", true),
				}, false, "200", true),
			},
			"/diary/{date}": oaMap{
				"get": oaOp("diary", "List diary entries for a date", []oaMap{
					oaParam("date", "path", "string", "ISO date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/diary/{date}/entries": oaMap{
				"post": oaOp("diary", "Log a food diary entry", []oaMap{
					oaParam("date", "path", "string", "ISO date YYYY-MM-DD", true),
				}, true, "201", true),
			},
			"/diary/entries/{entry_id}": oaMap{
				"patch": oaOp("diary", "Update a diary entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Diary entry ID", true),
				}, true, "200", true),
				"delete": oaOp("diary", "Delete a diary entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Diary entry ID", true),
				}, false, "204", true),
			},
			"/stats/daily/{date}": oaMap{
				"get": oaOp("stats", "Daily nutrition summary", []oaMap{
					oaParam("date", "path", "string", "ISO date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/stats/range": oaMap{
				"get": oaOp("stats", "Nutrition summary over a date range", []oaMap{
					oaParam("start", "query", "string", "Start date YYYY-MM-DD", true),
					oaParam("end", "query", "string", "End date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/journal": oaMap{
				"post": oaOp("journal", "Create journal entry", nil, true, "201", true),
				"get": oaOp("journal", "Get journal entries over a date range", []oaMap{
					oaParam("start", "query", "string", "Start date YYYY-MM-DD", true),
					oaParam("end", "query", "string", "End date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/journal/{date}": oaMap{
				"get": oaOp("journal", "Get journal entries for a date", []oaMap{
					oaParam("date", "path", "string", "ISO date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/journal/{entry_id}": oaMap{
				"patch": oaOp("journal", "Update a journal entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Journal entry ID", true),
				}, true, "200", true),
				"delete": oaOp("journal", "Delete a journal entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Journal entry ID", true),
				}, false, "204", true),
			},
			"/weight": oaMap{
				"post": oaOp("weight", "Log body weight", nil, true, "201", true),
				"get": oaOp("weight", "Get weight entries", []oaMap{
					oaParam("date", "query", "string", "Single date YYYY-MM-DD", false),
					oaParam("start", "query", "string", "Range start YYYY-MM-DD", false),
					oaParam("end", "query", "string", "Range end YYYY-MM-DD", false),
				}, false, "200", true),
			},
			"/weight/{entry_id}": oaMap{
				"patch": oaOp("weight", "Update weight entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Weight entry ID", true),
				}, true, "200", true),
				"delete": oaOp("weight", "Delete weight entry", []oaMap{
					oaParam("entry_id", "path", "integer", "Weight entry ID", true),
				}, false, "204", true),
			},
			"/recipes": oaMap{
				"post": oaOp("recipes", "Create recipe", nil, true, "201", true),
				"get": oaOp("recipes", "List recipes", []oaMap{
					oaParam("limit", "query", "integer", "Max results (default 20)", false),
					oaParam("offset", "query", "integer", "Offset (default 0)", false),
				}, false, "200", true),
			},
			"/recipes/{recipe_id}": oaMap{
				"get": oaOp("recipes", "Get recipe by ID", []oaMap{
					oaParam("recipe_id", "path", "integer", "Recipe ID", true),
				}, false, "200", true),
				"patch": oaOp("recipes", "Update recipe", []oaMap{
					oaParam("recipe_id", "path", "integer", "Recipe ID", true),
				}, true, "200", true),
				"delete": oaOp("recipes", "Delete recipe", []oaMap{
					oaParam("recipe_id", "path", "integer", "Recipe ID", true),
				}, false, "204", true),
			},
			"/kitchen/inventory": oaMap{
				"post": oaOp("kitchen", "Create or update kitchen inventory item", nil, true, "201", true),
				"get": oaOp("kitchen", "List kitchen inventory", []oaMap{
					oaParam("status", "query", "string", "Filter by status", false),
					oaParam("location", "query", "string", "Filter by location", false),
					oaParam("category", "query", "string", "Filter by category", false),
					oaParam("q", "query", "string", "Search query", false),
				}, false, "200", true),
			},
			"/kitchen/inventory/{item_id}": oaMap{
				"delete": oaOp("kitchen", "Delete kitchen inventory item", []oaMap{
					oaParam("item_id", "path", "integer", "Inventory item ID", true),
				}, false, "204", true),
			},
			"/kitchen/meals": oaMap{
				"post": oaOp("kitchen", "Create favorite meal", nil, true, "201", true),
				"get":  oaOp("kitchen", "List favorite meals", nil, false, "200", true),
			},
			"/kitchen/meals/{meal_id}": oaMap{
				"patch": oaOp("kitchen", "Update favorite meal privacy", []oaMap{
					oaParam("meal_id", "path", "integer", "Meal ID", true),
				}, true, "200", true),
			},
			"/kitchen/meals/{meal_id}/made": oaMap{
				"post": oaOp("kitchen", "Mark favorite meal made", []oaMap{
					oaParam("meal_id", "path", "integer", "Meal ID", true),
				}, false, "200", true),
			},
			"/kitchen/matches": oaMap{
				"post": oaOp("kitchen", "Rank meals from current kitchen memory", nil, true, "200", true),
			},
			"/kitchen/shopping-list": oaMap{
				"post": oaOp("kitchen", "Add shopping list item", nil, true, "201", true),
				"get": oaOp("kitchen", "List shopping list items", []oaMap{
					oaParam("checked", "query", "boolean", "Filter by checked state", false),
				}, false, "200", true),
			},
			"/kitchen/shopping-list/generate": oaMap{
				"post": oaOp("kitchen", "Generate shopping list items from selected meals", nil, true, "200", true),
			},
			"/kitchen/shopping-list/{item_id}": oaMap{
				"patch": oaOp("kitchen", "Check or uncheck shopping list item", []oaMap{
					oaParam("item_id", "path", "integer", "Shopping list item ID", true),
				}, true, "200", true),
			},
			"/activity/daily/{date}": oaMap{
				"get": oaOp("activity", "Get daily activity summary", []oaMap{
					oaParam("date", "path", "string", "ISO date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/activity/range": oaMap{
				"get": oaOp("activity", "Get daily activity over a date range", []oaMap{
					oaParam("start", "query", "string", "Start date YYYY-MM-DD", true),
					oaParam("end", "query", "string", "End date YYYY-MM-DD", true),
				}, false, "200", true),
			},
			"/imports/activity/steps": oaMap{
				"post": oaOp("imports", "Import hourly step count from Apple Shortcuts", nil, true, "200", true),
			},
			"/events/types": oaMap{
				"post": oaOp("events", "Define an event type", nil, true, "201", true),
				"get":  oaOp("events", "List event types", nil, false, "200", true),
			},
			"/events/types/{type_id}": oaMap{
				"get": oaOp("events", "Get an event type", []oaMap{
					oaParam("type_id", "path", "integer", "Event type ID", true),
				}, false, "200", true),
				"patch": oaOp("events", "Update an event type", []oaMap{
					oaParam("type_id", "path", "integer", "Event type ID", true),
				}, true, "200", true),
				"delete": oaOp("events", "Delete an event type", []oaMap{
					oaParam("type_id", "path", "integer", "Event type ID", true),
					oaParam("cascade", "query", "boolean", "Also delete logged events of this type", false),
				}, false, "204", true),
			},
			"/events/summary": oaMap{
				"get": oaOp("events", "Summarize events by type", []oaMap{
					oaParam("start", "query", "string", "Earliest date YYYY-MM-DD", false),
					oaParam("end", "query", "string", "Latest date YYYY-MM-DD", false),
				}, false, "200", true),
			},
			"/events": oaMap{
				"post": oaOp("events", "Log an event", nil, true, "201", true),
				"get": oaOp("events", "List events", []oaMap{
					oaParam("start", "query", "string", "Earliest date YYYY-MM-DD", false),
					oaParam("end", "query", "string", "Latest date YYYY-MM-DD", false),
					oaParam("event_type_id", "query", "integer", "Filter by event type ID", false),
					oaParam("limit", "query", "integer", "Max results (1-500, default 100)", false),
					oaParam("offset", "query", "integer", "Offset (default 0)", false),
				}, false, "200", true),
			},
			"/events/{event_id}": oaMap{
				"get": oaOp("events", "Get an event", []oaMap{
					oaParam("event_id", "path", "integer", "Event ID", true),
				}, false, "200", true),
				"patch": oaOp("events", "Update an event", []oaMap{
					oaParam("event_id", "path", "integer", "Event ID", true),
				}, true, "200", true),
				"delete": oaOp("events", "Delete an event", []oaMap{
					oaParam("event_id", "path", "integer", "Event ID", true),
				}, false, "204", true),
			},
			"/users/me": oaMap{
				"get": oaOp("users", "Get current user", nil, false, "200", true),
			},
			"/users": oaMap{
				"get":  oaOp("users", "List users (admin)", nil, false, "200", true),
				"post": oaOp("users", "Create user (admin)", nil, true, "201", true),
			},
			"/users/{user_id}/token": oaMap{
				"post": oaOp("users", "Rotate user token (admin)", []oaMap{
					oaParam("user_id", "path", "integer", "User ID", true),
				}, false, "200", true),
			},
		},
	}
}
