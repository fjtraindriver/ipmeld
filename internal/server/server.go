// Package server exposes the merged IP lookup over HTTP.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/fjtraindriver/ipmeld/internal/config"
	"github.com/fjtraindriver/ipmeld/internal/geo"
	"github.com/fjtraindriver/ipmeld/internal/update"
)

type Server struct {
	cfg       *config.Config
	version   string
	startedAt time.Time
	engine    atomic.Pointer[geo.Engine]
	updater   *update.Updater
}

func New(cfg *config.Config, version string, engine *geo.Engine, updater *update.Updater) *Server {
	s := &Server{cfg: cfg, version: version, startedAt: time.Now(), updater: updater}
	s.engine.Store(engine)
	return s
}

// Reload rebuilds the engine from the data directory and swaps it in.
// In-flight requests finish on the old engine, which is closed shortly after.
func (s *Server) Reload() error {
	next, err := geo.Load(s.cfg.DataDir)
	if err != nil {
		return err
	}
	old := s.engine.Swap(next)
	if old != nil {
		time.AfterFunc(3*time.Second, old.Close)
	}
	log.Printf("server: engine reloaded from %s", s.cfg.DataDir)
	return nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleRoot)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.Handle("GET /v1/lookup", s.queryAuth(http.HandlerFunc(s.handleLookup)))
	mux.Handle("POST /v1/batch", s.queryAuth(http.HandlerFunc(s.handleBatch)))
	mux.HandleFunc("GET /v1/version", s.handleVersion)
	mux.Handle("POST /v1/admin/reload", s.adminAuth(http.HandlerFunc(s.handleReload)))
	mux.Handle("POST /v1/admin/update", s.adminAuth(http.HandlerFunc(s.handleUpdate)))
	return mux
}

func (s *Server) tokenOK(r *http.Request) bool {
	got := r.Header.Get("X-API-Key")
	if got == "" {
		if auth := r.Header.Get("Authorization"); len(auth) > 7 && auth[:7] == "Bearer " {
			got = auth[7:]
		}
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
}

func (s *Server) queryAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.RequireToken && s.cfg.Token != "" && !s.tokenOK(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) adminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Token == "" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin endpoints disabled: set IPMELD_TOKEN"})
			return
		}
		if !s.tokenOK(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service":     "ipmeld",
		"version":     s.version,
		"description": "Merged IP geolocation service: ip2region + DB-IP Lite",
		"endpoints":   []string{"GET /v1/lookup?ip=", "POST /v1/batch", "GET /v1/version", "GET /healthz"},
		"attribution": "IP Geolocation by DB-IP (https://db-ip.com)",
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if s.engine.Load() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "no engine loaded"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("ip")
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ip parameter"})
		return
	}
	writeJSON(w, http.StatusOK, s.engine.Load().Lookup(addr))
}

type batchRequest struct {
	IPs []string `json:"ips"`
}

type batchItem struct {
	*geo.Result
	Error string `json:"error,omitempty"`
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if len(req.IPs) > 1000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at most 1000 ips per request"})
		return
	}
	engine := s.engine.Load()
	results := make([]*batchItem, 0, len(req.IPs))
	for _, raw := range req.IPs {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			results = append(results, &batchItem{
				Result: &geo.Result{IP: raw, Source: "none"},
				Error:  "invalid ip",
			})
			continue
		}
		results = append(results, &batchItem{Result: engine.Lookup(addr)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"service":    "ipmeld",
		"version":    s.version,
		"started_at": s.startedAt,
	}
	if engine := s.engine.Load(); engine != nil {
		out["databases"] = engine.Infos()
	}
	if s.updater != nil {
		out["update"] = s.updater.Status()
		if hist, err := s.updater.History(20); err == nil {
			out["update_history"] = hist
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if err := s.Reload(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reloaded"})
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if s.updater == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "auto update is disabled"})
		return
	}
	if r.URL.Query().Get("wait") == "true" {
		if err := s.updater.Run(r.Context()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, s.updater.Status())
		return
	}
	go func() {
		if err := s.updater.Run(r.Context()); err != nil {
			log.Printf("server: manual update failed: %v", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "update started"})
}
