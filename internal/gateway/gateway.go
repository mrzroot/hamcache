package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
	"github.com/mrzroot/hamcache/internal/storage"
)

type Config struct {
	ListenAddr            string
	RequireAuth           bool
	AllowLoopbackUpstream bool
	MaxDownloadBytes      int64
	MaxConcurrentUpstream int
	HTTPTimeout           time.Duration
	NPMUpstream           string
	PyPIUpstream          string
	DockerUpstream        string
}

func DefaultConfig() Config {
	return Config{
		ListenAddr:            "127.0.0.1:4873",
		RequireAuth:           false,
		AllowLoopbackUpstream: false,
		MaxDownloadBytes:      512 * 1024 * 1024, // 512 MiB per artifact
		MaxConcurrentUpstream: 16,
		HTTPTimeout:           90 * time.Second,
		NPMUpstream:           "https://registry.npmjs.org",
		PyPIUpstream:          "https://pypi.org",
		DockerUpstream:        "https://registry-1.docker.io",
	}
}

// RegistryAdapter defines an extensible upstream package registry integration.
type RegistryAdapter interface {
	Name() string
	Prefix() string
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

type Gateway struct {
	cfg      Config
	store    *storage.Store
	client   *http.Client
	sem      chan struct{}
	adapters []RegistryAdapter

	inflightMu sync.Mutex
	inflight   map[string]*inflightCall
}

type inflightCall struct {
	wg  sync.WaitGroup
	art *storage.Artifact
	err error
}

func New(cfg Config, store *storage.Store) (*Gateway, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:4873"
	}
	if !security.IsLocalhostAddr(cfg.ListenAddr) {
		// Security rule: never expose an unauthenticated non-localhost proxy by default.
		cfg.RequireAuth = true
	}
	if cfg.MaxDownloadBytes <= 0 {
		cfg.MaxDownloadBytes = 512 * 1024 * 1024
	}
	if cfg.MaxConcurrentUpstream <= 0 {
		cfg.MaxConcurrentUpstream = 16
	}
	if cfg.HTTPTimeout <= 0 {
		cfg.HTTPTimeout = 90 * time.Second
	}

	g := &Gateway{
		cfg:   cfg,
		store: store,
		client: &http.Client{
			Timeout: cfg.HTTPTimeout,
		},
		sem:      make(chan struct{}, cfg.MaxConcurrentUpstream),
		inflight: make(map[string]*inflightCall),
	}

	if cfg.NPMUpstream != "" {
		if _, err := security.ValidateUpstreamURL(cfg.NPMUpstream, cfg.AllowLoopbackUpstream); err != nil {
			return nil, fmt.Errorf("npm upstream: %w", err)
		}
		g.adapters = append(g.adapters, NewNPMAdapter(g, strings.TrimRight(cfg.NPMUpstream, "/")))
	}
	if cfg.PyPIUpstream != "" {
		if _, err := security.ValidateUpstreamURL(cfg.PyPIUpstream, cfg.AllowLoopbackUpstream); err != nil {
			return nil, fmt.Errorf("pypi upstream: %w", err)
		}
		g.adapters = append(g.adapters, NewPyPIAdapter(g, strings.TrimRight(cfg.PyPIUpstream, "/")))
	}
	if cfg.DockerUpstream != "" {
		if _, err := security.ValidateUpstreamURL(cfg.DockerUpstream, cfg.AllowLoopbackUpstream); err != nil {
			return nil, fmt.Errorf("docker upstream: %w", err)
		}
		g.adapters = append(g.adapters, NewDockerAdapter(g, strings.TrimRight(cfg.DockerUpstream, "/")))
	}
	return g, nil
}

func (g *Gateway) Config() Config {
	return g.cfg
}

func (g *Gateway) RegisterAdapter(a RegistryAdapter) {
	g.adapters = append(g.adapters, a)
}

func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, adapter := range g.adapters {
		a := adapter
		prefix := a.Prefix()
		mux.Handle(prefix, g.withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.ServeHTTP(w, r)
		})))
	}
	return mux
}

func (g *Gateway) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.cfg.RequireAuth {
			tok := security.ExtractBearerOrBasicToken(r)
			if !g.store.VerifyToken(tok) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="hamcache"`)
				http.Error(w, "unauthorized: valid HAMCACHE access token required", http.StatusUnauthorized)
				g.store.RecordRequest("auth", r.Method, r.URL.Path, http.StatusUnauthorized, false, 0, 0, r.RemoteAddr, "unauthorized")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// FetchAndCacheArtifact serves from local CAS if present and intact; otherwise fetches from upstreamURL
// using singleflight deduplication so concurrent clients share one upstream download.
func (g *Gateway) FetchAndCacheArtifact(ctx context.Context, w http.ResponseWriter, r *http.Request, key, ecosystem, pkgName, pkgVer, upstreamURL string) {
	start := time.Now()
	if art, rc, err := g.store.Get(key); err == nil {
		defer rc.Close()
		w.Header().Set("Content-Type", art.ContentType)
		w.Header().Set("X-Hamcache-Cache", "HIT")
		w.Header().Set("X-Hamcache-SHA256", art.SHA256)
		w.WriteHeader(http.StatusOK)
		n, _ := io.Copy(w, rc)
		g.store.RecordRequest(ecosystem, r.Method, r.URL.Path, http.StatusOK, true, n, time.Since(start).Milliseconds(), r.RemoteAddr, "")
		return
	}

	if _, err := security.ValidateUpstreamURL(upstreamURL, g.cfg.AllowLoopbackUpstream); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		g.store.RecordRequest(ecosystem, r.Method, r.URL.Path, http.StatusBadGateway, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}

	art, err := g.downloadOnce(ctx, key, ecosystem, pkgName, pkgVer, upstreamURL)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, security.ErrSizeExceeded) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, fmt.Sprintf("upstream fetch failed: %v", err), status)
		g.store.RecordRequest(ecosystem, r.Method, r.URL.Path, status, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}

	_, rc, err := g.store.Get(art.Key)
	if err != nil {
		http.Error(w, "cached artifact verification failed", http.StatusInternalServerError)
		g.store.RecordRequest(ecosystem, r.Method, r.URL.Path, http.StatusInternalServerError, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", art.ContentType)
	w.Header().Set("X-Hamcache-Cache", "MISS")
	w.Header().Set("X-Hamcache-SHA256", art.SHA256)
	w.WriteHeader(http.StatusOK)
	n, _ := io.Copy(w, rc)
	g.store.RecordRequest(ecosystem, r.Method, r.URL.Path, http.StatusOK, false, n, time.Since(start).Milliseconds(), r.RemoteAddr, "")
}

// PrefetchURL downloads and caches a URL directly without an HTTP client response writer.
func (g *Gateway) PrefetchURL(ctx context.Context, key, ecosystem, pkgName, pkgVer, upstreamURL string) (*storage.Artifact, error) {
	if art, rc, err := g.store.Get(key); err == nil {
		_ = rc.Close()
		return art, nil
	}
	if _, err := security.ValidateUpstreamURL(upstreamURL, g.cfg.AllowLoopbackUpstream); err != nil {
		return nil, err
	}
	return g.downloadOnce(ctx, key, ecosystem, pkgName, pkgVer, upstreamURL)
}

func (g *Gateway) downloadOnce(ctx context.Context, key, ecosystem, pkgName, pkgVer, upstreamURL string) (*storage.Artifact, error) {
	g.inflightMu.Lock()
	if call, exists := g.inflight[key]; exists {
		g.inflightMu.Unlock()
		call.wg.Wait()
		return call.art, call.err
	}
	call := &inflightCall{}
	call.wg.Add(1)
	g.inflight[key] = call
	g.inflightMu.Unlock()

	defer func() {
		call.wg.Done()
		g.inflightMu.Lock()
		delete(g.inflight, key)
		g.inflightMu.Unlock()
	}()

	select {
	case g.sem <- struct{}{}:
		defer func() { <-g.sem }()
	case <-ctx.Done():
		call.err = ctx.Err()
		return nil, call.err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		call.err = err
		return nil, err
	}
	req.Header.Set("User-Agent", "hamcache/0.1")

	resp, err := g.client.Do(req)
	if err != nil {
		call.err = err
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		call.err = fmt.Errorf("upstream status %d", resp.StatusCode)
		return nil, call.err
	}

	if resp.ContentLength > g.cfg.MaxDownloadBytes && g.cfg.MaxDownloadBytes > 0 {
		call.err = security.ErrSizeExceeded
		return nil, call.err
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}

	limited := security.LimitedReader(resp.Body, g.cfg.MaxDownloadBytes)
	art, err := g.store.Put(key, ecosystem, pkgName, pkgVer, ct, limited)
	if err != nil {
		call.err = err
		return nil, err
	}
	call.art = art
	return art, nil
}

func (g *Gateway) fetchMetadata(ctx context.Context, upstreamURL string, accept string) (int, string, []byte, error) {
	if _, err := security.ValidateUpstreamURL(upstreamURL, g.cfg.AllowLoopbackUpstream); err != nil {
		return http.StatusBadGateway, "", nil, err
	}
	select {
	case g.sem <- struct{}{}:
		defer func() { <-g.sem }()
	case <-ctx.Done():
		return http.StatusGatewayTimeout, "", nil, ctx.Err()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		return http.StatusBadGateway, "", nil, err
	}
	req.Header.Set("User-Agent", "hamcache/0.1")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return http.StatusBadGateway, "", nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return http.StatusBadGateway, "", nil, err
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), body, nil
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func rewriteBodyBytes(body []byte, oldBase, newBase string) []byte {
	return bytes.ReplaceAll(body, []byte(oldBase), []byte(newBase))
}
