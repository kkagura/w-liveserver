package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveRoot(t *testing.T) {
	root := t.TempDir()

	got, err := resolveRoot(root)
	if err != nil {
		t.Fatalf("resolveRoot returned error: %v", err)
	}

	want, err := filepath.Abs(root)
	if err != nil {
		t.Fatalf("filepath.Abs returned error: %v", err)
	}

	if got != want {
		t.Fatalf("resolveRoot() = %q, want %q", got, want)
	}
}

func TestFindAvailableListener(t *testing.T) {
	listener, port, err := findAvailableListener(defaultHost, 1, maxPortAttempts)
	if err != nil {
		t.Fatalf("findAvailableListener returned error: %v", err)
	}
	defer listener.Close()

	if port < 1 || port > maxPortAttempts {
		t.Fatalf("port = %d, want between 1 and %d", port, maxPortAttempts)
	}
}

func TestSPAFallbackServesIndexForRoute(t *testing.T) {
	root := t.TempDir()
	indexPath := filepath.Join(root, "index.html")
	if err := os.WriteFile(indexPath, []byte("<h1>app</h1>"), 0644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}

	handler := newStaticHandler(root, true)
	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "<h1>app</h1>") {
		t.Fatalf("body = %q, want index.html content", rec.Body.String())
	}
}

func TestSPAFallbackKeepsMissingAsset404(t *testing.T) {
	root := t.TempDir()
	indexPath := filepath.Join(root, "index.html")
	if err := os.WriteFile(indexPath, []byte("<h1>app</h1>"), 0644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}

	handler := newStaticHandler(root, true)
	req := httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
