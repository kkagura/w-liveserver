package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	appName         = "w-liveserver"
	version         = "0.2.0"
	defaultHost     = "127.0.0.1"
	defaultPort     = 3000
	maxPortAttempts = 100
)

type options struct {
	root    string
	host    string
	port    int
	open    bool
	spa     bool
	watch   bool
	version bool
}

func main() {
	log.SetFlags(0)

	opts := parseOptions()
	if opts.version {
		fmt.Printf("%s %s\n", appName, version)
		return
	}

	root, err := resolveRoot(opts.root)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}

	listener, port, err := findAvailableListener(opts.host, opts.port, maxPortAttempts)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}

	handler := newStaticHandler(root, opts.spa)
	var reloader *liveReloader
	if opts.watch {
		reloader, err = newLiveReloader(root)
		if err != nil {
			listener.Close()
			log.Fatalf("Error: start live reload: %v", err)
		}
		defer reloader.Close()
		handler = reloader.handler(handler)
	}

	server := &http.Server{
		Handler: handler,
	}

	localURL := buildBrowserURL(opts.host, port)
	printStartupInfo(root, opts.host, port, localURL, opts.spa, opts.watch)

	if opts.open {
		if err := openBrowser(localURL); err != nil {
			log.Printf("Open browser failed: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Error: %v", err)
		}
	case <-ctx.Done():
		fmt.Println("\nShutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Shutdown failed: %v", err)
		}
	}
}

func parseOptions() options {
	opts := options{}

	flag.StringVar(&opts.root, "root", ".", "static files root directory")
	flag.StringVar(&opts.root, "r", ".", "static files root directory")
	flag.StringVar(&opts.host, "host", defaultHost, "host to listen on")
	flag.StringVar(&opts.host, "H", defaultHost, "host to listen on")
	flag.IntVar(&opts.port, "port", defaultPort, "start port")
	flag.IntVar(&opts.port, "p", defaultPort, "start port")
	flag.BoolVar(&opts.open, "open", false, "open browser after server starts")
	flag.BoolVar(&opts.open, "o", false, "open browser after server starts")
	flag.BoolVar(&opts.spa, "spa", false, "enable SPA fallback to index.html")
	flag.BoolVar(&opts.watch, "watch", false, "watch files and reload the browser")
	flag.BoolVar(&opts.version, "version", false, "print version")

	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "%s %s\n\n", appName, version)
		fmt.Fprintf(flag.CommandLine.Output(), "Usage:\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  %s [options]\n\n", appName)
		fmt.Fprintf(flag.CommandLine.Output(), "Options:\n")
		flag.PrintDefaults()
	}

	flag.Parse()
	return opts
}

func resolveRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("root cannot be empty")
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}

	info, err := os.Stat(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("root does not exist: %s", absRoot)
		}
		return "", fmt.Errorf("stat root: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("root is not a directory: %s", absRoot)
	}

	return absRoot, nil
}

func findAvailableListener(host string, startPort int, maxAttempts int) (net.Listener, int, error) {
	if startPort < 1 || startPort > 65535 {
		return nil, 0, fmt.Errorf("port must be between 1 and 65535")
	}
	if maxAttempts < 1 {
		return nil, 0, fmt.Errorf("max port attempts must be greater than 0")
	}

	endPort := startPort + maxAttempts - 1
	if endPort > 65535 {
		endPort = 65535
	}

	var lastErr error
	for port := startPort; port <= endPort; port++ {
		addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
		listener, err := net.Listen("tcp", addr)
		if err == nil {
			return listener, port, nil
		}
		lastErr = err
	}

	return nil, 0, fmt.Errorf("no available port from %d to %d: %w", startPort, endPort, lastErr)
}

func newStaticHandler(root string, spa bool) http.Handler {
	fileServer := http.FileServer(http.Dir(root))
	if !spa {
		return fileServer
	}

	indexPath := filepath.Join(root, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			fileServer.ServeHTTP(w, r)
			return
		}

		cleanURLPath := path.Clean("/" + r.URL.Path)
		localPath := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(cleanURLPath, "/")))

		info, err := os.Stat(localPath)
		if err == nil {
			if info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		if !os.IsNotExist(err) {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		if path.Ext(cleanURLPath) != "" {
			fileServer.ServeHTTP(w, r)
			return
		}

		if _, err := os.Stat(indexPath); err != nil {
			fileServer.ServeHTTP(w, r)
			return
		}

		setContentTypeForIndex(w)
		http.ServeFile(w, r, indexPath)
	})
}

func setContentTypeForIndex(w http.ResponseWriter) {
	if w.Header().Get("Content-Type") != "" {
		return
	}

	contentType := mime.TypeByExtension(".html")
	if contentType == "" {
		contentType = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
}

func buildBrowserURL(host string, port int) string {
	browserHost := host
	if browserHost == "" || browserHost == "0.0.0.0" || browserHost == "::" || browserHost == "[::]" {
		browserHost = defaultHost
	}

	if strings.Contains(browserHost, ":") && !strings.HasPrefix(browserHost, "[") {
		browserHost = "[" + browserHost + "]"
	}

	return fmt.Sprintf("http://%s:%d", browserHost, port)
}

func printStartupInfo(root string, host string, port int, localURL string, spa bool, watch bool) {
	fmt.Printf("%s %s\n\n", appName, version)
	fmt.Printf("Root: %s\n", root)
	fmt.Printf("Listen: %s\n", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	fmt.Printf("Local: %s\n", localURL)
	fmt.Printf("SPA fallback: %s\n", enabledText(spa))
	fmt.Printf("Live reload: %s\n\n", enabledText(watch))
	fmt.Println("Press Ctrl+C to stop.")
}

func enabledText(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

func openBrowser(url string) error {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}

	return cmd.Start()
}
