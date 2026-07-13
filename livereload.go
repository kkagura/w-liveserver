package main

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/gorilla/websocket"
)

const (
	liveReloadPath     = "/__w_liveserver_ws"
	reloadDebounceTime = 150 * time.Millisecond
)

var ignoredWatchDirectories = map[string]struct{}{
	".git":         {},
	"node_modules": {},
}

type liveReloader struct {
	root     string
	watcher  *fsnotify.Watcher
	upgrader websocket.Upgrader

	mu      sync.Mutex
	clients map[*websocket.Conn]struct{}
	done    chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
}

func newLiveReloader(root string) (*liveReloader, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	r := &liveReloader{
		root:    root,
		watcher: watcher,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(_ *http.Request) bool { return true },
		},
		clients: make(map[*websocket.Conn]struct{}),
		done:    make(chan struct{}),
	}

	if err := r.addDirectories(root); err != nil {
		watcher.Close()
		return nil, err
	}

	r.wg.Add(1)
	go r.run()
	return r, nil
}

func (r *liveReloader) handler(next http.Handler) http.Handler {
	injected := injectLiveReload(next)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == liveReloadPath {
			r.serveWebSocket(w, req)
			return
		}
		injected.ServeHTTP(w, req)
	})
}

func (r *liveReloader) addDirectories(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			return nil
		}
		if path != r.root && shouldIgnoreWatchDirectory(entry.Name()) {
			return filepath.SkipDir
		}
		if err := r.watcher.Add(path); err != nil {
			return fmt.Errorf("watch %s: %w", path, err)
		}
		return nil
	})
}

func (r *liveReloader) run() {
	defer r.wg.Done()

	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-r.done:
			if timer != nil {
				timer.Stop()
			}
			return
		case event, ok := <-r.watcher.Events:
			if !ok {
				return
			}
			if r.handleEvent(event) {
				if timer == nil {
					timer = time.NewTimer(reloadDebounceTime)
				} else {
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(reloadDebounceTime)
				}
				timerC = timer.C
			}
		case err, ok := <-r.watcher.Errors:
			if ok {
				log.Printf("File watcher error: %v", err)
			}
		case <-timerC:
			r.broadcastReload()
			timerC = nil
		}
	}
}

func (r *liveReloader) handleEvent(event fsnotify.Event) bool {
	if shouldIgnoreWatchPath(r.root, event.Name) {
		return false
	}

	if event.Has(fsnotify.Create) {
		info, err := os.Stat(event.Name)
		if err == nil && info.IsDir() {
			if err := r.addDirectories(event.Name); err != nil {
				log.Printf("File watcher error: %v", err)
			}
			return false
		}
	}

	return event.Has(fsnotify.Create) || event.Has(fsnotify.Write) ||
		event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)
}

func (r *liveReloader) serveWebSocket(w http.ResponseWriter, req *http.Request) {
	conn, err := r.upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}

	r.mu.Lock()
	r.clients[conn] = struct{}{}
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		delete(r.clients, conn)
		r.mu.Unlock()
		conn.Close()
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (r *liveReloader) broadcastReload() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for conn := range r.clients {
		conn.SetWriteDeadline(time.Now().Add(time.Second))
		if err := conn.WriteMessage(websocket.TextMessage, []byte("reload")); err != nil {
			conn.Close()
			delete(r.clients, conn)
		}
	}
}

func (r *liveReloader) Close() error {
	var closeErr error
	r.once.Do(func() {
		close(r.done)
		closeErr = r.watcher.Close()

		r.mu.Lock()
		for conn := range r.clients {
			conn.Close()
			delete(r.clients, conn)
		}
		r.mu.Unlock()

		r.wg.Wait()
	})
	return closeErr
}

func injectLiveReload(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || !shouldInspectHTMLRequest(req.URL.Path) {
			next.ServeHTTP(w, req)
			return
		}

		captured := newCapturedResponse()
		next.ServeHTTP(captured, req)

		body := captured.body.Bytes()
		contentType := captured.header.Get("Content-Type")
		if captured.status == http.StatusOK && strings.Contains(contentType, "text/html") {
			body = addReloadScript(body)
		}

		copyHeaders(w.Header(), captured.header)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(captured.status)
		_, _ = w.Write(body)
	})
}

func shouldInspectHTMLRequest(urlPath string) bool {
	extension := strings.ToLower(filepath.Ext(urlPath))
	return extension == "" || extension == ".html" || extension == ".htm"
}

type capturedResponse struct {
	header      http.Header
	body        bytes.Buffer
	status      int
	wroteHeader bool
}

func newCapturedResponse() *capturedResponse {
	return &capturedResponse{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (r *capturedResponse) Header() http.Header {
	return r.header
}

func (r *capturedResponse) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.status = status
	r.wroteHeader = true
}

func (r *capturedResponse) Write(data []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.body.Write(data)
}

func addReloadScript(body []byte) []byte {
	if bytes.Contains(body, []byte(liveReloadPath)) {
		return body
	}

	const script = `<script>(function(){function connect(){var protocol=location.protocol==="https:"?"wss://":"ws://";var socket=new WebSocket(protocol+location.host+"/__w_liveserver_ws");socket.onmessage=function(event){if(event.data==="reload")location.reload()};socket.onclose=function(){setTimeout(connect,1000)}}connect()})()</script>`
	lowerBody := bytes.ToLower(body)
	if index := bytes.LastIndex(lowerBody, []byte("</body>")); index >= 0 {
		result := make([]byte, 0, len(body)+len(script))
		result = append(result, body[:index]...)
		result = append(result, script...)
		result = append(result, body[index:]...)
		return result
	}

	return append(append([]byte(nil), body...), script...)
}

func copyHeaders(dst http.Header, src http.Header) {
	for key, values := range src {
		dst[key] = append([]string(nil), values...)
	}
}

func shouldIgnoreWatchDirectory(name string) bool {
	_, ignored := ignoredWatchDirectories[name]
	return ignored
}

func shouldIgnoreWatchPath(root string, filePath string) bool {
	relative, err := filepath.Rel(root, filePath)
	if err != nil {
		return true
	}
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if shouldIgnoreWatchDirectory(part) {
			return true
		}
	}

	name := filepath.Base(filePath)
	return strings.HasSuffix(name, "~") || strings.HasSuffix(name, ".tmp") ||
		strings.HasSuffix(name, ".swp") || name == ".DS_Store"
}
