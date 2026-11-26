package app

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
)

// OpenAPI builds the native API description from the routes actually
// mounted under /api/v1 (TC-29-001), so the contract can never drift from
// the server. Request/response bodies are documented per module in
// internal/modules/<m>/WIRING.md; this document pins the route surface,
// authentication and the common error envelope.
func (a *App) OpenAPI() ([]byte, error) {
	mux, ok := a.native.(chi.Routes)
	if !ok {
		return nil, nil
	}
	public := a.publicRoutes()
	paths := map[string]map[string]any{}
	err := chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = normalizeRoute(route)
		if method == "HEAD" || route == "" {
			return nil
		}
		p := "/api/v1" + route
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		op := map[string]any{
			"operationId": operationID(method, route),
			"tags":        []string{tag(route)},
			"responses": map[string]any{
				"2XX":     map[string]any{"description": "Success"},
				"400":     ref("Error"),
				"401":     ref("Error"),
				"403":     ref("Error"),
				"404":     ref("Error"),
				"422":     ref("Error"),
				"default": ref("Error"),
			},
		}
		if params := pathParams(route); len(params) > 0 {
			op["parameters"] = params
		}
		if public[method+" "+route] {
			op["security"] = []any{}
		}
		if method == "POST" || method == "PUT" || method == "PATCH" {
			op["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}}
		}
		paths[p][strings.ToLower(method)] = op
		return nil
	})
	if err != nil {
		return nil, err
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{"title": "TrackCore native API", "version": a.Build.Version,
			"description": "Generated from mounted routes. Payloads: internal/modules/*/WIRING.md. Errors use the common envelope. Cookie sessions require X-CSRF-Token on unsafe methods."},
		"servers":  []any{map[string]any{"url": "/"}},
		"paths":    paths,
		"security": []any{map[string]any{"session": []any{}}, map[string]any{"bearer": []any{}}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"session": map[string]any{"type": "apiKey", "in": "cookie", "name": "tc_session"},
				"bearer":  map[string]any{"type": "http", "scheme": "bearer"},
			},
			"schemas": map[string]any{
				"Error": map[string]any{"type": "object", "required": []string{"error"}, "properties": map[string]any{
					"error": map[string]any{"type": "object", "required": []string{"code", "message", "requestId"}, "properties": map[string]any{
						"code": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"},
						"requestId": map[string]any{"type": "string"}, "details": map[string]any{}}}}},
			},
		},
	}
	return json.MarshalIndent(doc, "", "  ")
}

func ref(name string) map[string]any {
	return map[string]any{"description": name, "content": map[string]any{"application/json": map[string]any{
		"schema": map[string]any{"$ref": "#/components/schemas/" + name}}}}
}

// publicRoutes returns method+route pairs mounted without authentication.
func (a *App) publicRoutes() map[string]bool {
	out := map[string]bool{}
	r := chi.NewRouter()
	order, _ := a.Registry.Order()
	for _, id := range order {
		if !a.Registry.Enabled(id) {
			continue
		}
		m, _ := a.Registry.Get(id)
		if pr, ok := m.(interface{ PublicRoutes(chi.Router) }); ok {
			pr.PublicRoutes(r)
		}
	}
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		out[method+" "+normalizeRoute(route)] = true
		return nil
	})
	return out
}

var paramRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)(:[^}]*)?\}`)

func normalizeRoute(r string) string {
	r = strings.ReplaceAll(r, "/*/", "/")
	r = strings.TrimSuffix(r, "/*")
	r = paramRe.ReplaceAllString(r, "{$1}")
	if len(r) > 1 {
		r = strings.TrimSuffix(r, "/")
	}
	return r
}

func pathParams(route string) []any {
	var out []any
	for _, m := range paramRe.FindAllStringSubmatch(route, -1) {
		out = append(out, map[string]any{"name": m[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
	}
	return out
}

func tag(route string) string {
	parts := strings.Split(strings.Trim(route, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "root"
	}
	return parts[0]
}

func operationID(method, route string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, seg := range strings.Split(strings.Trim(route, "/"), "/") {
		seg = strings.Trim(seg, "{}")
		for _, w := range strings.FieldsFunc(seg, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
			if w == "" {
				continue
			}
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return b.String()
}

// RouteList returns "METHOD /api/v1/path" entries, sorted.
func (a *App) RouteList() []string {
	var out []string
	if mux, ok := a.native.(chi.Routes); ok {
		_ = chi.Walk(mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			out = append(out, method+" /api/v1"+normalizeRoute(route))
			return nil
		})
	}
	sort.Strings(out)
	return out
}
