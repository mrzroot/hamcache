package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mrzroot/hamcache/internal/gateway"
	"github.com/mrzroot/hamcache/internal/security"
	"github.com/mrzroot/hamcache/internal/storage"
)

type Server struct {
	store     *storage.Store
	gw        *gateway.Gateway
	webDist   string
	startedAt time.Time
}

func NewServer(store *storage.Store, gw *gateway.Gateway, webDist string) *Server {
	return &Server{
		store:     store,
		gw:        gw,
		webDist:   webDist,
		startedAt: time.Now().UTC(),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	gwHandler := s.gw.Handler()

	// Package registry proxy routes
	mux.Handle("/npm/", gwHandler)
	mux.Handle("/pypi/", gwHandler)
	mux.Handle("/v2/", gwHandler)

	// Admin REST API
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/stats", s.withAdminAuth(s.handleStats))
	mux.HandleFunc("/api/artifacts", s.withAdminAuth(s.handleArtifacts))
	mux.HandleFunc("/api/requests", s.withAdminAuth(s.handleRequests))
	mux.HandleFunc("/api/tokens", s.withAdminAuth(s.handleTokens))
	mux.HandleFunc("/api/cache/clean", s.withAdminAuth(s.handleClean))

	// Web UI (if web/dist exists)
	mux.HandleFunc("/", s.handleWeb)
	return withCORS(mux)
}

func (s *Server) withAdminAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.gw.Config().RequireAuth {
			tok := security.ExtractBearerOrBasicToken(r)
			if !s.store.VerifyToken(tok) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "valid access token required"})
				return
			}
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"service":        "hamcache",
		"version":        "0.1.0",
		"listen_addr":    s.gw.Config().ListenAddr,
		"auth_required":  s.gw.Config().RequireAuth,
		"uptime_seconds": int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetStats()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleArtifacts(w http.ResponseWriter, r *http.Request) {
	eco := r.URL.Query().Get("ecosystem")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	arts, err := s.store.ListArtifacts(eco, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": arts})
}

func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	reqs, err := s.store.ListRequests(limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		toks, err := s.store.ListTokens()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"tokens": toks})
	case http.MethodPost:
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token name required"})
			return
		}
		plain, rec, err := s.store.CreateToken(strings.TrimSpace(body.Name))
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "record": rec})
	case http.MethodDelete:
		id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid id required"})
			return
		}
		if err := s.store.RevokeToken(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleClean(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	count, freed, err := s.store.Clean(0)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": count, "freed_bytes": freed})
}

func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if s.webDist == "" {
		writeJSON(w, http.StatusOK, map[string]string{"service": "hamcache", "ui": "not bundled; run web build"})
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if clean == "." {
		clean = "index.html"
	}
	candidate := filepath.Join(s.webDist, clean)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		http.ServeFile(w, r, candidate)
		return
	}
	indexPath := filepath.Join(s.webDist, "index.html")
	if _, err := os.Stat(indexPath); err == nil {
		http.ServeFile(w, r, indexPath)
		return
	}
	http.NotFound(w, r)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Hamcache-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
