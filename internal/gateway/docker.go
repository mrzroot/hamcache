package gateway

import (
	"net/http"
	"strings"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
)

// DockerAdapter caches Docker Registry V2 blobs (/v2/<repo>/blobs/<digest>) and proxies manifests.
type DockerAdapter struct {
	gw       *Gateway
	upstream string
}

func NewDockerAdapter(gw *Gateway, upstream string) *DockerAdapter {
	return &DockerAdapter{gw: gw, upstream: upstream}
}

func (d *DockerAdapter) Name() string   { return "docker" }
func (d *DockerAdapter) Prefix() string { return "/v2/" }

func (d *DockerAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/v2/" {
		w.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
		w.WriteHeader(http.StatusOK)
		return
	}

	rel := strings.TrimPrefix(r.URL.Path, "/v2/")
	cleanRel, err := security.SanitizeRelPath(rel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Immutable blob path: <repo>/blobs/<digest>
	if idx := strings.Index(cleanRel, "/blobs/"); idx >= 0 {
		repo := cleanRel[:idx]
		digest := cleanRel[idx+len("/blobs/"):]
		key := "docker:" + digest
		upstreamURL := d.upstream + "/v2/" + cleanRel
		d.gw.FetchAndCacheArtifact(r.Context(), w, r, key, "docker", repo, digest, upstreamURL)
		return
	}

	// Manifest path: <repo>/manifests/<ref>
	start := time.Now()
	upstreamURL := d.upstream + "/v2/" + cleanRel
	status, ct, body, err := d.gw.fetchMetadata(r.Context(), upstreamURL, r.Header.Get("Accept"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		d.gw.store.RecordRequest("docker", r.Method, r.URL.Path, http.StatusBadGateway, false, 0, time.Since(start).Milliseconds(), r.RemoteAddr, err.Error())
		return
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	d.gw.store.RecordRequest("docker", r.Method, r.URL.Path, status, false, int64(len(body)), time.Since(start).Milliseconds(), r.RemoteAddr, "")
}
