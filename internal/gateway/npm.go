package gateway

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
)

type NPMAdapter struct {
	gw       *Gateway
	upstream string
}

func NewNPMAdapter(gw *Gateway, upstream string) *NPMAdapter {
	return &NPMAdapter{gw: gw, upstream: upstream}
}

func (n *NPMAdapter) Name() string   { return "npm" }
func (n *NPMAdapter) Prefix() string { return "/npm/" }

func (n *NPMAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, "/npm/")
	cleanRel, err := security.SanitizeRelPath(rel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Tarball requests contain "/-/" and end with .tgz
	if strings.Contains(cleanRel, "/-/") && strings.HasSuffix(cleanRel, ".tgz") {
		key := "npm:" + cleanRel
		pkgName, ver := parseNPMTarballPath(cleanRel)
		upstreamURL := n.upstream + "/" + cleanRel
		n.gw.FetchAndCacheArtifact(r.Context(), w, r, key, "npm", pkgName, ver, upstreamURL)
		return
	}

	// Metadata request: cache short-term or serve cached fallback when upstream is unreachable
	start := time.Now()
	metaKey := "npm-meta:" + cleanRel
	upstreamURL := n.upstream + "/" + cleanRel
	status, ct, body, err := n.gw.fetchMetadata(r.Context(), upstreamURL, r.Header.Get("Accept"))
	if err == nil && status == http.StatusOK {
		// Rewrite upstream tarball URLs so npm clients pull tarballs through HAMCACHE
		rewritten := rewriteBodyBytes(body, n.upstream+"/", requestBaseURL(r)+"/npm/")
		if ct == "" {
			ct = "application/json"
		}
		_, _ = n.gw.store.Put(metaKey, "npm-meta", cleanRel, "latest", ct, bytes.NewReader(rewritten))
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Hamcache-Cache", "MISS")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rewritten)
		n.gw.store.RecordRequest("npm", r.Method, r.URL.Path, http.StatusOK, false, int64(len(rewritten)), time.Since(start).Milliseconds(), r.RemoteAddr, "")
		return
	}

	// Offline/upstream-unavailable fallback: serve cached metadata if available
	if art, rc, cacheErr := n.gw.store.Get(metaKey); cacheErr == nil {
		defer rc.Close()
		w.Header().Set("Content-Type", art.ContentType)
		w.Header().Set("X-Hamcache-Cache", "HIT-OFFLINE")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, rc)
		n.gw.store.RecordRequest("npm", r.Method, r.URL.Path, http.StatusOK, true, art.SizeBytes, time.Since(start).Milliseconds(), r.RemoteAddr, "upstream unavailable; served cached metadata")
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		n.gw.store.RecordRequest("npm", r.Method, r.URL.Path, http.StatusBadGateway, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
	n.gw.store.RecordRequest("npm", r.Method, r.URL.Path, status, false, int64(len(body)), time.Since(start).Milliseconds(), r.RemoteAddr, "")
}

func parseNPMTarballPath(rel string) (string, string) {
	idx := strings.Index(rel, "/-/")
	if idx < 0 {
		return rel, ""
	}
	pkg := rel[:idx]
	file := strings.TrimSuffix(rel[idx+3:], ".tgz")
	base := pkg
	if slash := strings.LastIndex(pkg, "/"); slash >= 0 {
		base = pkg[slash+1:]
	}
	ver := strings.TrimPrefix(file, base+"-")
	return pkg, ver
}
