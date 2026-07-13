package main

import (
	"fmt"
	"net"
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
	listener, port, err := findAvailableListener(defaultHost, defaultPort, maxPortAttempts)
	if err != nil {
		t.Fatalf("findAvailableListener returned error: %v", err)
	}
	defer listener.Close()

	if port < defaultPort || port >= defaultPort+maxPortAttempts {
		t.Fatalf("port = %d, want between %d and %d", port, defaultPort, defaultPort+maxPortAttempts-1)
	}
}

func TestFindAvailableListenerSkipsOccupiedPort(t *testing.T) {
	occupied, err := net.Listen("tcp", net.JoinHostPort(defaultHost, "0"))
	if err != nil {
		t.Fatalf("reserve occupied port: %v", err)
	}
	defer occupied.Close()

	startPort := occupied.Addr().(*net.TCPAddr).Port
	if startPort > 65535-maxPortAttempts {
		t.Skip("not enough ports remain after the reserved port")
	}

	listener, port, err := findAvailableListener(defaultHost, startPort, maxPortAttempts)
	if err != nil {
		t.Fatalf("findAvailableListener returned error: %v", err)
	}
	defer listener.Close()

	if port <= startPort {
		t.Fatalf("port = %d, want a port after occupied port %d", port, startPort)
	}
	if listener.Addr().String() != net.JoinHostPort(defaultHost, fmt.Sprintf("%d", port)) {
		t.Fatalf("listener address = %q, want selected port %d", listener.Addr(), port)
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
