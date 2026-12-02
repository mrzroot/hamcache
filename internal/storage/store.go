package storage

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound         = errors.New("artifact not found")
	ErrCorruptArtifact  = errors.New("artifact failed integrity verification")
	ErrQuotaExceeded    = errors.New("artifact exceeds configured total storage quota")
)

type Artifact struct {
	Key         string    `json:"key"`
	Ecosystem   string    `json:"ecosystem"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	ContentType string    `json:"content_type"`
	SHA256      string    `json:"sha256"`
	SizeBytes   int64     `json:"size_bytes"`
	HitCount    int64     `json:"hit_count"`
	CreatedAt   time.Time `json:"created_at"`
	LastAccess  time.Time `json:"last_accessed_at"`
}

type RequestLog struct {
	ID         int64     `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Ecosystem  string    `json:"ecosystem"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	StatusCode int       `json:"status_code"`
	CacheHit   bool      `json:"cache_hit"`
	BytesSent  int64     `json:"bytes_sent"`
	LatencyMs  int64     `json:"latency_ms"`
	ClientIP   string    `json:"client_ip"`
	ErrorMsg   string    `json:"error_msg,omitempty"`
}

type Stats struct {
	TotalArtifacts int64   `json:"total_artifacts"`
	TotalBytes     int64   `json:"total_bytes"`
	QuotaBytes     int64   `json:"quota_bytes"`
	TotalRequests  int64   `json:"total_requests"`
	CacheHits      int64   `json:"cache_hits"`
	CacheMisses    int64   `json:"cache_misses"`
	FailedRequests int64   `json:"failed_requests"`
	HitRatio       float64 `json:"hit_ratio"`
	BytesSaved     int64   `json:"bytes_saved"`
	AvgLatencyMs   float64 `json:"avg_latency_ms"`
}

type TokenRecord struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct {
	rootDir    string
	blobsDir   string
	db         *sql.DB
	quotaBytes int64
	mu         sync.Mutex
}

// NewStore initializes content-addressed blob storage and SQLite metadata.
func NewStore(rootDir string, quotaBytes int64) (*Store, error) {
	if rootDir == "" {
		return nil, errors.New("rootDir cannot be empty")
	}
	if quotaBytes <= 0 {
		quotaBytes = 2 * 1024 * 1024 * 1024 // 2 GiB default
	}
	blobsDir := filepath.Join(rootDir, "blobs", "sha256")
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create blobs dir: %w", err)
	}
	dbPath := filepath.Join(rootDir, "hamcache.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{
		rootDir:    rootDir,
		blobsDir:   blobsDir,
		db:         db,
		quotaBytes: quotaBytes,
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) QuotaBytes() int64 {
	return s.quotaBytes
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS artifacts (
	key TEXT PRIMARY KEY,
	ecosystem TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	version TEXT NOT NULL DEFAULT '',
	content_type TEXT NOT NULL DEFAULT 'application/octet-stream',
	sha256 TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	hit_count INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	last_accessed_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_artifacts_lru ON artifacts(last_accessed_at ASC);
CREATE INDEX IF NOT EXISTS idx_artifacts_sha ON artifacts(sha256);

CREATE TABLE IF NOT EXISTS requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp INTEGER NOT NULL,
	ecosystem TEXT NOT NULL,
	method TEXT NOT NULL,
	path TEXT NOT NULL,
	status_code INTEGER NOT NULL,
	cache_hit INTEGER NOT NULL,
	bytes_sent INTEGER NOT NULL,
	latency_ms INTEGER NOT NULL,
	client_ip TEXT NOT NULL DEFAULT '',
	error_msg TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_requests_ts ON requests(timestamp DESC);

CREATE TABLE IF NOT EXISTS tokens (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	prefix TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
);
`
	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) blobPath(shaHex string) (string, error) {
	if len(shaHex) != 64 {
		return "", errors.New("invalid sha256 digest length")
	}
	for _, c := range shaHex {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", errors.New("invalid sha256 hex character")
		}
	}
	dir := filepath.Join(s.blobsDir, shaHex[:2])
	return filepath.Join(dir, shaHex), nil
}

// Put streams content to a temporary file, computes its SHA-256, deduplicates the blob,
// enforces storage quota via LRU eviction, and records artifact metadata.
func (s *Store) Put(key, ecosystem, name, version, contentType string, r io.Reader) (*Artifact, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("artifact key cannot be empty")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	tmpFile, err := os.CreateTemp(s.rootDir, "upload-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		_ = tmpFile.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmpFile, hasher), r)
	if err != nil {
		return nil, fmt.Errorf("stream artifact: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("close temp file: %w", err)
	}

	if n > s.quotaBytes {
		return nil, ErrQuotaExceeded
	}

	shaHex := hex.EncodeToString(hasher.Sum(nil))
	dest, err := s.blobPath(shaHex)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(dest); errors.Is(statErr, os.ErrNotExist) {
		if err := os.Rename(tmpPath, dest); err != nil {
			return nil, fmt.Errorf("promote blob: %w", err)
		}
		cleanup = false
	} else {
		// Duplicate blob already stored; temp file will be removed by defer.
	}

	now := time.Now().Unix()
	_, err = s.db.Exec(`
INSERT INTO artifacts (key, ecosystem, name, version, content_type, sha256, size_bytes, hit_count, created_at, last_accessed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	ecosystem=excluded.ecosystem,
	name=excluded.name,
	version=excluded.version,
	content_type=excluded.content_type,
	sha256=excluded.sha256,
	size_bytes=excluded.size_bytes,
	last_accessed_at=excluded.last_accessed_at
`, key, ecosystem, name, version, contentType, shaHex, n, now, now)
	if err != nil {
		return nil, fmt.Errorf("upsert artifact metadata: %w", err)
	}

	if err := s.evictToQuotaLocked(key); err != nil {
		return nil, err
	}

	return &Artifact{
		Key:         key,
		Ecosystem:   ecosystem,
		Name:        name,
		Version:     version,
		ContentType: contentType,
		SHA256:      shaHex,
		SizeBytes:   n,
		CreatedAt:   time.Unix(now, 0).UTC(),
		LastAccess:  time.Unix(now, 0).UTC(),
	}, nil
}

// Get verifies the blob's SHA-256 on disk before returning an open ReadCloser.
// If corruption is detected, it removes the corrupted entry and returns ErrCorruptArtifact.
func (s *Store) Get(key string) (*Artifact, io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	art, err := s.getMetaLocked(key)
	if err != nil {
		return nil, nil, err
	}

	bpath, err := s.blobPath(art.SHA256)
	if err != nil {
		_ = s.deleteLocked(key, art.SHA256)
		return nil, nil, ErrCorruptArtifact
	}

	f, err := os.Open(bpath)
	if err != nil {
		_ = s.deleteLocked(key, art.SHA256)
		return nil, nil, ErrCorruptArtifact
	}

	hasher := sha256.New()
	n, err := io.Copy(hasher, f)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != art.SHA256 || n != art.SizeBytes {
		_ = f.Close()
		_ = s.deleteLocked(key, art.SHA256)
		return nil, nil, ErrCorruptArtifact
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, nil, err
	}

	now := time.Now().Unix()
	_, _ = s.db.Exec(`UPDATE artifacts SET hit_count = hit_count + 1, last_accessed_at = ? WHERE key = ?`, now, key)
	art.HitCount++
	art.LastAccess = time.Unix(now, 0).UTC()

	return art, f, nil
}

// OpenBlobBySHA verifies and opens a blob directly by its SHA-256 digest (used by bundle creator).
func (s *Store) OpenBlobBySHA(shaHex string) (io.ReadCloser, int64, error) {
	bpath, err := s.blobPath(shaHex)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(bpath)
	if err != nil {
		return nil, 0, err
	}
	hasher := sha256.New()
	n, err := io.Copy(hasher, f)
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	if hex.EncodeToString(hasher.Sum(nil)) != shaHex {
		_ = f.Close()
		return nil, 0, ErrCorruptArtifact
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, n, nil
}

func (s *Store) getMetaLocked(key string) (*Artifact, error) {
	var a Artifact
	var createdAt, lastAccess int64
	err := s.db.QueryRow(`
SELECT key, ecosystem, name, version, content_type, sha256, size_bytes, hit_count, created_at, last_accessed_at
FROM artifacts WHERE key = ?`, key).Scan(
		&a.Key, &a.Ecosystem, &a.Name, &a.Version, &a.ContentType, &a.SHA256, &a.SizeBytes, &a.HitCount, &createdAt, &lastAccess,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.CreatedAt = time.Unix(createdAt, 0).UTC()
	a.LastAccess = time.Unix(lastAccess, 0).UTC()
	return &a, nil
}

func (s *Store) deleteLocked(key, shaHex string) error {
	if _, err := s.db.Exec(`DELETE FROM artifacts WHERE key = ?`, key); err != nil {
		return err
	}
	var refs int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE sha256 = ?`, shaHex).Scan(&refs); err == nil && refs == 0 {
		if bpath, err := s.blobPath(shaHex); err == nil {
			_ = os.Remove(bpath)
		}
	}
	return nil
}

// evictToQuotaLocked removes least-recently-accessed artifacts until deduplicated blob bytes <= quotaBytes.
func (s *Store) evictToQuotaLocked(protectedKey string) error {
	for {
		total, err := s.uniqueBlobBytesLocked()
		if err != nil || total <= s.quotaBytes {
			return err
		}
		var victimKey, victimSHA string
		err = s.db.QueryRow(`
SELECT key, sha256 FROM artifacts
WHERE key != ?
ORDER BY last_accessed_at ASC, created_at ASC
LIMIT 1`, protectedKey).Scan(&victimKey, &victimSHA)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.deleteLocked(victimKey, victimSHA); err != nil {
			return err
		}
	}
}

func (s *Store) uniqueBlobBytesLocked() (int64, error) {
	var total sql.NullInt64
	err := s.db.QueryRow(`
SELECT COALESCE(SUM(size_bytes), 0) FROM (
	SELECT sha256, MAX(size_bytes) AS size_bytes FROM artifacts GROUP BY sha256
)`).Scan(&total)
	return total.Int64, err
}

func (s *Store) ListArtifacts(ecosystem string, limit int) ([]Artifact, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var rows *sql.Rows
	var err error
	if ecosystem != "" {
		rows, err = s.db.Query(`
SELECT key, ecosystem, name, version, content_type, sha256, size_bytes, hit_count, created_at, last_accessed_at
FROM artifacts WHERE ecosystem = ? ORDER BY last_accessed_at DESC LIMIT ?`, ecosystem, limit)
	} else {
		rows, err = s.db.Query(`
SELECT key, ecosystem, name, version, content_type, sha256, size_bytes, hit_count, created_at, last_accessed_at
FROM artifacts ORDER BY last_accessed_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Artifact{}
	for rows.Next() {
		var a Artifact
		var createdAt, lastAccess int64
		if err := rows.Scan(&a.Key, &a.Ecosystem, &a.Name, &a.Version, &a.ContentType, &a.SHA256, &a.SizeBytes, &a.HitCount, &createdAt, &lastAccess); err != nil {
			return nil, err
		}
		a.CreatedAt = time.Unix(createdAt, 0).UTC()
		a.LastAccess = time.Unix(lastAccess, 0).UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// Clean removes all cached artifacts (or only those older than maxAge if maxAge > 0).
func (s *Store) Clean(maxAge time.Duration) (int64, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var rows *sql.Rows
	var err error
	if maxAge > 0 {
		cutoff := time.Now().Add(-maxAge).Unix()
		rows, err = s.db.Query(`SELECT key, sha256, size_bytes FROM artifacts WHERE last_accessed_at < ?`, cutoff)
	} else {
		rows, err = s.db.Query(`SELECT key, sha256, size_bytes FROM artifacts`)
	}
	if err != nil {
		return 0, 0, err
	}
	type item struct {
		key  string
		sha  string
		size int64
	}
	var victims []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.key, &it.sha, &it.size); err != nil {
			_ = rows.Close()
			return 0, 0, err
		}
		victims = append(victims, it)
	}
	_ = rows.Close()

	var count, freed int64
	for _, v := range victims {
		if err := s.deleteLocked(v.key, v.sha); err != nil {
			return count, freed, err
		}
		count++
		freed += v.size
	}
	return count, freed, nil
}

func (s *Store) RecordRequest(ecosystem, method, reqPath string, statusCode int, cacheHit bool, bytesSent, latencyMs int64, clientIP, errMsg string) {
	hitInt := 0
	if cacheHit {
		hitInt = 1
	}
	_, _ = s.db.Exec(`
INSERT INTO requests (timestamp, ecosystem, method, path, status_code, cache_hit, bytes_sent, latency_ms, client_ip, error_msg)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		time.Now().Unix(), ecosystem, method, reqPath, statusCode, hitInt, bytesSent, latencyMs, clientIP, errMsg)
}

func (s *Store) ListRequests(limit int) ([]RequestLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
SELECT id, timestamp, ecosystem, method, path, status_code, cache_hit, bytes_sent, latency_ms, client_ip, error_msg
FROM requests ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RequestLog{}
	for rows.Next() {
		var r RequestLog
		var ts int64
		var hit int
		if err := rows.Scan(&r.ID, &ts, &r.Ecosystem, &r.Method, &r.Path, &r.StatusCode, &hit, &r.BytesSent, &r.LatencyMs, &r.ClientIP, &r.ErrorMsg); err != nil {
			return nil, err
		}
		r.Timestamp = time.Unix(ts, 0).UTC()
		r.CacheHit = hit == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetStats() (*Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := &Stats{QuotaBytes: s.quotaBytes}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM artifacts`).Scan(&st.TotalArtifacts)
	st.TotalBytes, _ = s.uniqueBlobBytesLocked()
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(size_bytes * hit_count), 0) FROM artifacts`).Scan(&st.BytesSaved)
	_ = s.db.QueryRow(`
SELECT
	COUNT(*),
	COALESCE(SUM(CASE WHEN cache_hit = 1 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN cache_hit = 0 AND status_code < 400 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN status_code >= 400 THEN 1 ELSE 0 END), 0),
	COALESCE(AVG(latency_ms), 0)
FROM requests`).Scan(&st.TotalRequests, &st.CacheHits, &st.CacheMisses, &st.FailedRequests, &st.AvgLatencyMs)

	if st.TotalRequests > 0 {
		st.HitRatio = float64(st.CacheHits) / float64(st.TotalRequests)
	}
	return st, nil
}

func (s *Store) CreateToken(name string) (string, TokenRecord, error) {
	plain, hash, err := security.GenerateToken()
	if err != nil {
		return "", TokenRecord{}, err
	}
	prefix := plain
	if len(prefix) > 10 {
		prefix = prefix[:10] + "..."
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO tokens (name, prefix, token_hash, created_at) VALUES (?, ?, ?, ?)`, name, prefix, hash, now)
	if err != nil {
		return "", TokenRecord{}, err
	}
	id, _ := res.LastInsertId()
	return plain, TokenRecord{ID: id, Name: name, Prefix: prefix, CreatedAt: time.Unix(now, 0).UTC()}, nil
}

func (s *Store) VerifyToken(presented string) bool {
	if presented == "" {
		return false
	}
	hash := security.HashToken(presented)
	var stored string
	err := s.db.QueryRow(`SELECT token_hash FROM tokens WHERE token_hash = ?`, hash).Scan(&stored)
	if err != nil {
		return false
	}
	return security.ConstantTimeTokenMatch(presented, stored)
}

func (s *Store) ListTokens() ([]TokenRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, prefix, created_at FROM tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TokenRecord{}
	for rows.Next() {
		var t TokenRecord
		var ts int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &ts); err != nil {
			return nil, err
		}
		t.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RevokeToken(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE id = ?`, id)
	return err
}
