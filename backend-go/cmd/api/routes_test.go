package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/langa2007/nyle_store/backend-go/internal/auth"
	"github.com/langa2007/nyle_store/backend-go/internal/config"
)

type routeTestEmail struct{}

func (routeTestEmail) Send(context.Context, auth.Email) error { return nil }

type routeTestMedia struct{}

func (routeTestMedia) Upload(context.Context, string, string, io.Reader) (string, error) {
	return "https://media.example.test/image.png", nil
}

type manifestRoute struct {
	method string
	path   string
}

var routeParameter = regexp.MustCompile(`:([A-Za-z0-9_]+)`)

func TestMountedAndSupplementalRouteManifestsAreRegistered(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create SQL mock: %v", err)
	}
	defer db.Close()

	cfg := config.Config{
		JWTSecret:        "route-test-access-secret",
		JWTRefreshSecret: "route-test-refresh-secret",
		JWTExpires:       "2h",
	}
	services, _, err := newAPIServices(cfg, db, routeTestEmail{}, routeTestMedia{})
	if err != nil {
		t.Fatalf("construct API services: %v", err)
	}
	mux := http.NewServeMux()
	for _, service := range services {
		service.RegisterRoutes(mux)
	}

	mounted := loadManifestRoutes(t, "T031-mounted-routes.yaml", "status")
	if len(mounted) != 144 {
		t.Fatalf("mounted manifest contains %d declarations, want 144", len(mounted))
	}
	supplemental := loadManifestRoutes(t, "T038-unmounted-routes.yaml", "go_status")
	if len(supplemental) != 8 {
		t.Fatalf("supplemental manifest contains %d routes, want 8", len(supplemental))
	}

	mountedSet := make(map[string]manifestRoute)
	for _, route := range mounted {
		route.path = routeParameter.ReplaceAllString(route.path, "{$1}")
		if strings.HasSuffix(route.path, "/") && route.path != "/" {
			route.path = strings.TrimSuffix(route.path, "/")
		}
		mountedSet[route.method+" "+route.path] = route
	}
	if len(mountedSet) != 143 {
		t.Fatalf("mounted manifest contains %d unique paths, want 143", len(mountedSet))
	}
	routeSet := make(map[string]manifestRoute, len(mountedSet)+len(supplemental)+2)
	for key, route := range mountedSet {
		routeSet[key] = route
	}
	for _, route := range supplemental {
		route.path = routeParameter.ReplaceAllString(route.path, "{$1}")
		if strings.HasSuffix(route.path, "/") && route.path != "/" {
			route.path = strings.TrimSuffix(route.path, "/")
		}
		routeSet[route.method+" "+route.path] = route
	}
	for _, route := range []manifestRoute{
		{method: http.MethodPost, path: "/api/auth/google"},
		{method: http.MethodGet, path: "/api/orders/123"},
	} {
		routeSet[route.method+" "+route.path] = route
	}

	if len(routeSet) != 149 {
		t.Fatalf("combined route set contains %d unique paths, want 149", len(routeSet))
	}
	for _, route := range routeSet {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request := httptest.NewRequest(route.method, route.path, nil)
			_, pattern := mux.Handler(request)
			if pattern == "" {
				t.Errorf("%s %s has no registered Go route", route.method, route.path)
			}
		})
	}
	for _, path := range []string{"/api/vendors", "/api/vendors/"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if _, pattern := mux.Handler(request); pattern == "" {
			t.Errorf("GET %s has no registered Go route", path)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("route registration unexpectedly queried the database: %v", err)
	}
}

func loadManifestRoutes(t *testing.T, filename, statusField string) []manifestRoute {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve route test source location")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(currentFile), "../../.."))
	path := filepath.Join(repoRoot, ".github", "modernize", "rearchitecture", "artifacts", "checkpoints", filename)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read route manifest %s: %v", filename, err)
	}

	var inRoutes bool
	var method, route string
	var routes []manifestRoute
	for _, rawLine := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "routes:" {
			inRoutes = true
			continue
		}
		if !inRoutes {
			continue
		}
		if strings.HasPrefix(line, "- source:") {
			method, route = "", ""
			continue
		}
		if strings.HasPrefix(line, "method:") {
			method = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "method:")), `"'`)
		} else if strings.HasPrefix(line, "path:") {
			route = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "path:")), `"'`)
		} else if strings.HasPrefix(line, statusField+":") && method != "" && route != "" {
			status := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, statusField+":")), `"'`)
			if strings.Contains(status, "registered") || strings.Contains(status, "covered") {
				routes = append(routes, manifestRoute{method: method, path: route})
			}
			method, route = "", ""
		}
	}
	if len(routes) == 0 {
		t.Fatalf("manifest %s contains no usable routes", filename)
	}
	return routes
}
