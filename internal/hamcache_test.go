package hamcache_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrzroot/hamcache/internal/api"
	"github.com/mrzroot/hamcache/internal/bundle"
	"github.com/mrzroot/hamcache/internal/gateway"
	"github.com/mrzroot/hamcache/internal/resolver"
	"github.com/mrzroot/hamcache/internal/security"
	"github.com/mrzroot/hamcache/internal/storage"
)

func makeFakeTarball(name, ver string) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	content := []byte(fmt.Sprintf(`{"name":%q,"version":%q}`, name, ver))
	_ = tw.WriteHeader(&tar.Header{Name: "package/package.json", Mode: 0o644, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()
	_ = gw.Close()
	return buf.Bytes()
}

func TestNPMAndPyPICacheHitMissAndConcurrency(t *testing.T) {
	tarBytes := makeFakeTarball("persian-utils", "1.0.0")
	wheelBytes := []byte("PK\x03\x04fake-wheel-payload-for-hamcache-test")

	var npmTarHits atomic.Int32
	var pypiPkgHits atomic.Int32

	var npmServer *httptest.Server
	npmServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/persian-utils":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"persian-utils","versions":{"1.0.0":{"dist":{"tarball":"%s/persian-utils/-/persian-utils-1.0.0.tgz"}}}}`, npmServer.URL)
		case "/persian-utils/-/persian-utils-1.0.0.tgz":
			npmTarHits.Add(1)
			time.Sleep(40 * time.Millisecond) // allow concurrent requests to coalesce
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(tarBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer npmServer.Close()

	var pypiServer *httptest.Server
	pypiServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/simple/jalali-core/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><body><a href="%s/packages/jalali_core-0.2.0-py3-none-any.whl">jalali_core-0.2.0-py3-none-any.whl</a></body></html>`, pypiServer.URL)
		case "/packages/jalali_core-0.2.0-py3-none-any.whl":
			pypiPkgHits.Add(1)
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(wheelBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer pypiServer.Close()

	store, err := storage.NewStore(t.TempDir(), 50*1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := gateway.DefaultConfig()
	cfg.AllowLoopbackUpstream = true
	cfg.NPMUpstream = npmServer.URL
	cfg.PyPIUpstream = pypiServer.URL
	cfg.DockerUpstream = ""

	gw, err := gateway.New(cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(store, gw, "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Metadata rewrite check (npm)
	resp, err := http.Get(ts.URL + "/npm/persian-utils")
	if err != nil {
		t.Fatal(err)
	}
	metaBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(metaBody), "/npm/persian-utils/-/persian-utils-1.0.0.tgz") {
		t.Fatalf("expected rewritten tarball URL in metadata, got: %s", string(metaBody))
	}

	// 2. Concurrent tarball fetches should coalesce into 1 upstream hit
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := http.Get(ts.URL + "/npm/persian-utils/-/persian-utils-1.0.0.tgz")
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if !bytes.Equal(b, tarBytes) {
				t.Errorf("tarball content mismatch")
			}
		}()
	}
	wg.Wait()
	if got := npmTarHits.Load(); got != 1 {
		t.Fatalf("expected singleflight 1 upstream hit, got %d", got)
	}

	// 3. Subsequent fetch must be HIT
	r2, err := http.Get(ts.URL + "/npm/persian-utils/-/persian-utils-1.0.0.tgz")
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.Header.Get("X-Hamcache-Cache") != "HIT" {
		t.Fatalf("expected X-Hamcache-Cache=HIT, got %q", r2.Header.Get("X-Hamcache-Cache"))
	}

	// 4. PyPI simple rewrite + wheel cache hit/miss
	pr, err := http.Get(ts.URL + "/pypi/simple/jalali-core/")
	if err != nil {
		t.Fatal(err)
	}
	pBody, _ := io.ReadAll(pr.Body)
	pr.Body.Close()
	if !strings.Contains(string(pBody), "/pypi/packages/jalali_core-0.2.0-py3-none-any.whl") {
		t.Fatalf("expected rewritten PyPI URL, got: %s", string(pBody))
	}

	w1, _ := http.Get(ts.URL + "/pypi/packages/jalali_core-0.2.0-py3-none-any.whl")
	w1.Body.Close()
	w2, _ := http.Get(ts.URL + "/pypi/packages/jalali_core-0.2.0-py3-none-any.whl")
	w2.Body.Close()
	if pypiPkgHits.Load() != 1 || w2.Header.Get("X-Hamcache-Cache") != "HIT" {
		t.Fatalf("expected 1 PyPI upstream hit and second request HIT")
	}

	// 5. Stats check
	st, err := store.GetStats()
	if err != nil {
		t.Fatal(err)
	}
	if st.TotalArtifacts < 2 || st.CacheHits < 2 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}

func TestInterruptedDownloadAndCorruptionDetection(t *testing.T) {
	var failFirst atomic.Bool
	failFirst.Store(true)
	goodBytes := []byte("valid-package-archive-bytes-1234567890")

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failFirst.Swap(false) {
			// Simulate abrupt connection drop mid-transfer using Hijack
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "no hijack", 500)
				return
			}
			conn, bufw, err := hj.Hijack()
			if err != nil {
				return
			}
			_, _ = bufw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 1000\r\n\r\npartial")
			_ = bufw.Flush()
			_ = conn.Close()
			return
		}
		_, _ = w.Write(goodBytes)
	}))
	defer up.Close()

	dir := t.TempDir()
	store, err := storage.NewStore(dir, 10*1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	cfg := gateway.DefaultConfig()
	cfg.AllowLoopbackUpstream = true
	cfg.NPMUpstream = up.URL
	cfg.PyPIUpstream = ""
	cfg.DockerUpstream = ""
	gw, _ := gateway.New(cfg, store)
	ts := httptest.NewServer(api.NewServer(store, gw, "").Handler())
	defer ts.Close()

	// Interrupted download must fail and NOT poison cache
	r1, err := http.Get(ts.URL + "/npm/broken/-/broken-1.0.0.tgz")
	if err == nil {
		r1.Body.Close()
		if r1.StatusCode == http.StatusOK {
			t.Fatalf("expected interrupted download not to return 200")
		}
	}
	if _, _, err := store.Get("npm:broken/-/broken-1.0.0.tgz"); err == nil {
		t.Fatalf("interrupted download should not be cached")
	}

	// Retry succeeds and caches cleanly
	r2, err := http.Get(ts.URL + "/npm/broken/-/broken-1.0.0.tgz")
	if err != nil || r2.StatusCode != http.StatusOK {
		t.Fatalf("retry failed: %v", err)
	}
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if !bytes.Equal(b2, goodBytes) {
		t.Fatalf("unexpected retry body")
	}

	// Corrupt the blob on disk and verify Get detects corruption and purges it
	sum := sha256.Sum256(goodBytes)
	shaHex := hex.EncodeToString(sum[:])
	blobFile := filepath.Join(dir, "blobs", "sha256", shaHex[:2], shaHex)
	if err := os.WriteFile(blobFile, []byte("TAMPERED"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Get("npm:broken/-/broken-1.0.0.tgz"); err != storage.ErrCorruptArtifact {
		t.Fatalf("expected ErrCorruptArtifact, got %v", err)
	}
}

func TestOfflineBundleCreateVerifyRestore(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	srcStore, _ := storage.NewStore(srcDir, 10*1024*1024)
	defer srcStore.Close()

	pkgData := makeFakeTarball("iran-dates", "2.1.0")
	if _, err := srcStore.Put("npm:iran-dates/-/iran-dates-2.1.0.tgz", "npm", "iran-dates", "2.1.0", "application/gzip", bytes.NewReader(pkgData)); err != nil {
		t.Fatal(err)
	}

	bundlePath := filepath.Join(t.TempDir(), "project.hcb")
	m, err := bundle.Create(srcStore, bundlePath, "sample-app", nil)
	if err != nil || len(m.Entries) != 1 {
		t.Fatalf("bundle create failed: err=%v entries=%v", err, m)
	}

	if _, err := bundle.Verify(bundlePath); err != nil {
		t.Fatalf("bundle verify failed: %v", err)
	}

	dstStore, _ := storage.NewStore(dstDir, 10*1024*1024)
	defer dstStore.Close()

	_, count, err := bundle.Restore(dstStore, bundlePath)
	if err != nil || count != 1 {
		t.Fatalf("bundle restore failed: count=%d err=%v", count, err)
	}

	art, rc, err := dstStore.Get("npm:iran-dates/-/iran-dates-2.1.0.tgz")
	if err != nil {
		t.Fatal(err)
	}
	restoredBytes, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(restoredBytes, pkgData) || art.Name != "iran-dates" {
		t.Fatalf("restored artifact mismatch")
	}
}

func TestAuthLRUEvictionAndSecurity(t *testing.T) {
	// SSRF guard rejects private/loopback/metadata when allowLoopback=false
	for _, bad := range []string{
		"http://127.0.0.1:8080",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1:4873",
		"file:///etc/passwd",
	} {
		if _, err := security.ValidateUpstreamURL(bad, false); err == nil {
			t.Fatalf("expected SSRF rejection for %s", bad)
		}
	}

	// Path traversal guard
	for _, badPath := range []string{"../../etc/passwd", "a\\b", "../secret", ""} {
		if _, err := security.SanitizeRelPath(badPath); err == nil {
			t.Fatalf("expected path traversal rejection for %q", badPath)
		}
	}

	// LRU eviction under tight 150-byte quota
	store, _ := storage.NewStore(t.TempDir(), 150)
	defer store.Close()

	_, _ = store.Put("k1", "npm", "a", "1", "application/octet-stream", bytes.NewReader(bytes.Repeat([]byte("A"), 80)))
	time.Sleep(1100 * time.Millisecond) // distinct unix second timestamp for deterministic LRU order
	_, _ = store.Put("k2", "npm", "b", "1", "application/octet-stream", bytes.NewReader(bytes.Repeat([]byte("B"), 80)))

	// k1 should have been evicted to fit k2 under 150B quota
	if _, _, err := store.Get("k1"); err != storage.ErrNotFound {
		t.Fatalf("expected k1 evicted, got err=%v", err)
	}
	if _, rc, err := store.Get("k2"); err != nil {
		t.Fatalf("expected k2 retained, got err=%v", err)
	} else {
		rc.Close()
	}

	// Auth enforcement when RequireAuth=true (and automatic on non-localhost)
	plainTok, _, err := store.CreateToken("ci-runner")
	if err != nil {
		t.Fatal(err)
	}
	cfg := gateway.DefaultConfig()
	cfg.ListenAddr = "0.0.0.0:4873" // non-localhost forces RequireAuth=true
	cfg.NPMUpstream = ""
	cfg.PyPIUpstream = ""
	cfg.DockerUpstream = ""
	gw, err := gateway.New(cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	if !gw.Config().RequireAuth {
		t.Fatalf("non-localhost binding must enforce RequireAuth")
	}

	ts := httptest.NewServer(api.NewServer(store, gw, "").Handler())
	defer ts.Close()

	unauthResp, _ := http.Get(ts.URL + "/api/stats")
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthResp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/stats", nil)
	req.Header.Set("Authorization", "Bearer "+plainTok)
	authResp, _ := http.DefaultClient.Do(req)
	authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", authResp.StatusCode)
	}
}

func TestLockfileResolvers(t *testing.T) {
	dir := t.TempDir()

	_ = os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(`{
		"packages": {
			"": {"name": "demo"},
			"node_modules/chalk": {"version": "5.3.0", "resolved": "https://registry.npmjs.org/chalk/-/chalk-5.3.0.tgz"}
		}
	}`), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), []byte("packages:\n  /zod@3.24.1:\n    resolution:\n      tarball: https://registry.npmjs.org/zod/-/zod-3.24.1.tgz\n"), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "yarn.lock"), []byte("nanoid@^5.0.0:\n  version \"5.0.7\"\n  resolved \"https://registry.yarnpkg.com/nanoid/-/nanoid-5.0.7.tgz\"\n"), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("fastapi==0.111.0\npydantic>=2.6.0\n# comment\n"), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "poetry.lock"), []byte("[[package]]\nname = \"httpx\"\nversion = \"0.27.0\"\n"), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "uv.lock"), []byte("[[package]]\nname = \"uvicorn\"\nversion = \"0.29.0\"\n"), 0o644)

	deps, matched, err := resolver.ResolveProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) != 6 {
		t.Fatalf("expected 6 lockfiles matched, got %v", matched)
	}
	if len(deps) != 7 {
		t.Fatalf("expected 7 resolved dependencies, got %d (%+v)", len(deps), deps)
	}
}

func TestDockerRegistryV2Adapter(t *testing.T) {
	blobBytes := []byte("fake-oci-layer-tar-gzip-content")
	var blobHits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/library/alpine/manifests/3.20":
			w.Header().Set("Content-Type", "application/vnd.docker.distribution.manifest.v2+json")
			_, _ = w.Write([]byte(`{"schemaVersion":2}`))
		case "/v2/library/alpine/blobs/sha256:abcd1234":
			blobHits.Add(1)
			_, _ = w.Write(blobBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()

	store, _ := storage.NewStore(t.TempDir(), 10*1024*1024)
	defer store.Close()

	cfg := gateway.DefaultConfig()
	cfg.AllowLoopbackUpstream = true
	cfg.NPMUpstream = ""
	cfg.PyPIUpstream = ""
	cfg.DockerUpstream = up.URL
	gw, _ := gateway.New(cfg, store)
	ts := httptest.NewServer(api.NewServer(store, gw, "").Handler())
	defer ts.Close()

	mResp, err := http.Get(ts.URL + "/v2/library/alpine/manifests/3.20")
	if err != nil || mResp.StatusCode != 200 {
		t.Fatalf("manifest fetch failed: %v", err)
	}
	mResp.Body.Close()

	b1, _ := http.Get(ts.URL + "/v2/library/alpine/blobs/sha256:abcd1234")
	b1.Body.Close()
	b2, _ := http.Get(ts.URL + "/v2/library/alpine/blobs/sha256:abcd1234")
	b2.Body.Close()
	if blobHits.Load() != 1 || b2.Header.Get("X-Hamcache-Cache") != "HIT" {
		t.Fatalf("expected 1 upstream Docker blob hit and second HIT, got hits=%d header=%s", blobHits.Load(), b2.Header.Get("X-Hamcache-Cache"))
	}
}
