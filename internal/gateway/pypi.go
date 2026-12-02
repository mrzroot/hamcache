package gateway

import (
	"bytes"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
)

type PyPIAdapter struct {
	gw       *Gateway
	upstream string
}

func NewPyPIAdapter(gw *Gateway, upstream string) *PyPIAdapter {
	return &PyPIAdapter{gw: gw, upstream: upstream}
}

func (p *PyPIAdapter) Name() string   { return "pypi" }
func (p *PyPIAdapter) Prefix() string { return "/pypi/" }

func (p *PyPIAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, "/pypi/")
	cleanRel, err := security.SanitizeRelPath(rel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Package artifacts: /pypi/packages/...
	if strings.HasPrefix(cleanRel, "packages/") {
		key := "pypi:" + cleanRel
		filename := path.Base(cleanRel)
		pkgName, pkgVer := parsePyPIFilename(filename)
		upstreamURL := p.upstream + "/" + cleanRel
		p.gw.FetchAndCacheArtifact(r.Context(), w, r, key, "pypi", pkgName, pkgVer, upstreamURL)
		return
	}

	// PEP 503 Simple index: /pypi/simple/<pkg>/
	start := time.Now()
	upstreamPath := "/" + cleanRel
	if strings.HasSuffix(r.URL.Path, "/") && !strings.HasSuffix(upstreamPath, "/") {
		upstreamPath += "/"
	}
	upstreamURL := p.upstream + upstreamPath
	metaKey := "pypi-meta:" + cleanRel

	status, ct, body, err := p.gw.fetchMetadata(r.Context(), upstreamURL, r.Header.Get("Accept"))
	if err == nil && status == http.StatusOK {
		base := requestBaseURL(r)
		rewritten := rewriteBodyBytes(body, p.upstream+"/packages/", base+"/pypi/packages/")
		rewritten = rewriteBodyBytes(rewritten, "https://files.pythonhosted.org/packages/", base+"/pypi/packages/")
		if ct == "" {
			ct = "text/html; charset=utf-8"
		}
		_, _ = p.gw.store.Put(metaKey, "pypi-meta", cleanRel, "index", ct, bytes.NewReader(rewritten))
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Hamcache-Cache", "MISS")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rewritten)
		p.gw.store.RecordRequest("pypi", r.Method, r.URL.Path, http.StatusOK, false, int64(len(rewritten)), time.Since(start).Milliseconds(), r.RemoteAddr, "")
		return
	}

	if art, rc, cacheErr := p.gw.store.Get(metaKey); cacheErr == nil {
		defer rc.Close()
		w.Header().Set("Content-Type", art.ContentType)
		w.Header().Set("X-Hamcache-Cache", "HIT-OFFLINE")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, rc)
		p.gw.store.RecordRequest("pypi", r.Method, r.URL.Path, http.StatusOK, true, art.SizeBytes, time.Since(start).Milliseconds(), r.RemoteAddr, "upstream unavailable; served cached index")
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		p.gw.store.RecordRequest("pypi", r.Method, r.URL.Path, http.StatusBadGateway, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
	p.gw.store.RecordRequest("pypi", r.Method, r.URL.Path, status, false, int64(len(body)), time.Since(start).Milliseconds(), r.RemoteAddr, "")
}

func parsePyPIFilename(filename string) (string, string) {
	trimmed := strings.TrimSuffix(filename, ".tar.gz")
	trimmed = strings.TrimSuffix(trimmed, ".whl")
	parts := strings.Split(trimmed, "-")
	if len(parts) >= 2 {
		return parts[0], parts[1]
	}
	return filename, ""
}
