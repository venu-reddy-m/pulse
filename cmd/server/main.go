// Command server runs pulse, a small HTTP service built to demonstrate
// operational reliability practices: graceful shutdown, readiness draining,
// structured logging, and health endpoints suitable for Kubernetes probes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	port := getenv("PORT", "8080")
	srv := newServer(logger)

	httpServer := &http.Server{
		Addr:         ":" + port,
		Handler:      srv.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Run the server in the background so main can wait for shutdown signals.
	go func() {
		logger.Info("server starting", "addr", httpServer.Addr)
		srv.ready.Store(true)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	// Block until we receive a termination signal (SIGTERM is what Kubernetes
	// sends before killing a pod).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	// Flip readiness to false first so the load balancer stops sending new
	// traffic, then give in-flight requests time to finish before exiting.
	logger.Info("shutdown signal received, draining")
	srv.ready.Store(false)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	logger.Info("shutdown complete")
}

type server struct {
	log   *slog.Logger
	ready atomic.Bool
}

func newServer(log *slog.Logger) *server {
	return &server{log: log}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /work", s.handleWork)
	mux.HandleFunc("GET /healthz", s.handleHealthz) // liveness: is the process alive?
	mux.HandleFunc("GET /readyz", s.handleReadyz)   // readiness: should we get traffic?
	return s.logRequests(mux)
}

// logRequests is a tiny middleware that emits one structured log line per
// request, including status and latency — the raw material for an SLO later.
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func (s *server) handleRoot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"service": "pulse",
		"message": "ok",
	})
}

// handleWork simulates a unit of real work with variable latency and an
// occasional failure. This is the endpoint a latency/availability SLO will be
// defined against in a later version.
func (s *server) handleWork(w http.ResponseWriter, r *http.Request) {
	time.Sleep(time.Duration(rand.Intn(50)) * time.Millisecond)
	if rand.Float64() < 0.02 { // ~2% simulated error rate
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "work failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": "done"})
}

func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

func (s *server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if !s.ready.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
