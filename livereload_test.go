package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestInjectLiveReloadIntoHTML(t *testing.T) {
	handler := injectLiveReload(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><h1>app</h1></body></html>"))
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if !strings.Contains(body, liveReloadPath) {
		t.Fatalf("body does not contain live reload script: %q", body)
	}
	if strings.Index(body, liveReloadPath) > strings.Index(strings.ToLower(body), "</body>") {
		t.Fatalf("live reload script was not injected before </body>: %q", body)
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(rec.Body.Bytes())) {
		t.Fatalf("Content-Length = %q, want %d", got, len(rec.Body.Bytes()))
	}
}

func TestInjectLiveReloadLeavesNonHTMLUnchanged(t *testing.T) {
	const content = "body { color: red; }"
	handler := injectLiveReload(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write([]byte(content))
	}))
	req := httptest.NewRequest(http.MethodGet, "/style.css", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Body.String() != content {
		t.Fatalf("body = %q, want %q", rec.Body.String(), content)
	}
}

func TestLiveReloaderBroadcastsFileChanges(t *testing.T) {
	root := t.TempDir()
	reloader, err := newLiveReloader(root)
	if err != nil {
		t.Fatalf("newLiveReloader returned error: %v", err)
	}
	defer reloader.Close()

	server := httptest.NewServer(reloader.handler(http.NotFoundHandler()))
	defer server.Close()

	webSocketURL := "ws" + strings.TrimPrefix(server.URL, "http") + liveReloadPath
	conn, _, err := websocket.DefaultDialer.Dial(webSocketURL, nil)
	if err != nil {
		t.Fatalf("connect live reload websocket: %v", err)
	}
	defer conn.Close()

	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<h1>changed</h1>"), 0644); err != nil {
		t.Fatalf("write watched file: %v", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set websocket deadline: %v", err)
	}
	_, message, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read live reload message: %v", err)
	}
	if string(message) != "reload" {
		t.Fatalf("message = %q, want %q", message, "reload")
	}
}

func TestShouldIgnoreWatchPath(t *testing.T) {
	root := t.TempDir()
	cases := []string{
		filepath.Join(root, ".git", "index"),
		filepath.Join(root, "node_modules", "package", "index.js"),
		filepath.Join(root, "page.html.tmp"),
		filepath.Join(root, "page.html~"),
	}

	for _, filePath := range cases {
		if !shouldIgnoreWatchPath(root, filePath) {
			t.Errorf("shouldIgnoreWatchPath(%q) = false, want true", filePath)
		}
	}
}
