package api

import (
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	"q8528board/internal/hardware"
	"q8528board/internal/platform"
)

// Server composes modular API routes and embedded SPA static serving.
type Server struct {
	version       string
	provider      platform.HardwareProvider
	hardware      *hardware.Service
	pollInterval  time.Duration
	historyWindow time.Duration
	fanLogPath    string
	staticFS      fs.FS
	modules       []Module
}

// ServerOptions configures the HTTP API server.
type ServerOptions struct {
	Version       string
	Provider      platform.HardwareProvider
	Hardware      *hardware.Service
	PollInterval  time.Duration
	HistoryWindow time.Duration
	FanLogPath    string
	StaticFS      fs.FS
}

// NewServer constructs a Server ready for module registration.
func NewServer(opts ServerOptions) *Server {
	return &Server{
		version:       opts.Version,
		provider:      opts.Provider,
		hardware:      opts.Hardware,
		pollInterval:  opts.PollInterval,
		historyWindow: opts.HistoryWindow,
		fanLogPath:    opts.FanLogPath,
		staticFS:      opts.StaticFS,
	}
}

// RegisterModule attaches a feature module to the API server.
func (s *Server) RegisterModule(m Module) {
	s.modules = append(s.modules, m)
}

// Handler builds the full http.Handler with recovery middleware and SPA fallback.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/v1/system/info", s.handleSystemInfo)

	for _, mod := range s.modules {
		mod.RegisterRoutes(mux)
	}

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "API 接口不存在", "")
	})

	mux.Handle("/", s.spaHandler())

	return recoverMiddleware(mux)
}

func (s *Server) spaHandler() http.Handler {
	if s.staticFS == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Q8528Board API is running. Frontend assets not embedded.\n"))
		})
	}

	fileServer := http.FileServer(http.FS(s.staticFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		if info, err := fs.Stat(s.staticFS, cleanPath); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleanPath, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// SPA fallback to index.html for client-side routes (/fan, /logs, future /leds, etc.).
		indexBytes, err := fs.ReadFile(s.staticFS, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Q8528Board API is running. Build frontend with `npm --prefix web run build`.\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic recovered on %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务器内部错误", "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
