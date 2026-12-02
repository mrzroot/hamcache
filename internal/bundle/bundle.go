package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mrzroot/hamcache/internal/security"
	"github.com/mrzroot/hamcache/internal/storage"
)

const FormatVersion = "hamcache-bundle-v1"

type ManifestEntry struct {
	Key         string `json:"key"`
	Ecosystem   string `json:"ecosystem"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	ContentType string `json:"content_type"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ArchivePath string `json:"archive_path"`
}

type Manifest struct {
	FormatVersion string          `json:"format_version"`
	ProjectName   string          `json:"project_name"`
	CreatedAt     time.Time       `json:"created_at"`
	Entries       []ManifestEntry `json:"entries"`
}

// Create packages matching cached artifacts (or all cached artifacts if keysFilter is empty)
// into a portable, integrity-verified .hcb tar.gz archive.
func Create(store *storage.Store, outputPath, projectName string, keysFilter map[string]bool) (*Manifest, error) {
	if projectName == "" {
		projectName = "hamcache-project"
	}
	arts, err := store.ListArtifacts("", 1000)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, err
	}
	outFile, err := os.Create(outputPath)
	if err != nil {
		return nil, err
	}
	defer outFile.Close()

	gw := gzip.NewWriter(outFile)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	manifest := &Manifest{
		FormatVersion: FormatVersion,
		ProjectName:   projectName,
		CreatedAt:     time.Now().UTC(),
		Entries:       []ManifestEntry{},
	}

	writtenBlobs := make(map[string]bool)
	for _, a := range arts {
		if len(keysFilter) > 0 && !keysFilter[a.Key] {
			continue
		}
		arcPath := "blobs/" + a.SHA256
		manifest.Entries = append(manifest.Entries, ManifestEntry{
			Key:         a.Key,
			Ecosystem:   a.Ecosystem,
			Name:        a.Name,
			Version:     a.Version,
			ContentType: a.ContentType,
			SHA256:      a.SHA256,
			SizeBytes:   a.SizeBytes,
			ArchivePath: arcPath,
		})

		if writtenBlobs[a.SHA256] {
			continue
		}
		rc, sz, err := store.OpenBlobBySHA(a.SHA256)
		if err != nil {
			return nil, fmt.Errorf("read blob %s: %w", a.SHA256, err)
		}
		hdr := &tar.Header{
			Name: arcPath,
			Mode: 0o644,
			Size: sz,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = rc.Close()
			return nil, err
		}
		if _, err := io.Copy(tw, rc); err != nil {
			_ = rc.Close()
			return nil, err
		}
		_ = rc.Close()
		writtenBlobs[a.SHA256] = true
	}

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := tw.WriteHeader(&tar.Header{
		Name: "manifest.json",
		Mode: 0o644,
		Size: int64(len(manifestBytes)),
	}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return manifest, outFile.Close()
}

// Verify checks archive structure, path safety, manifest presence, and SHA-256 of every blob.
func Verify(bundlePath string) (*Manifest, error) {
	manifest, blobs, err := readBundle(bundlePath)
	if err != nil {
		return nil, err
	}
	for _, e := range manifest.Entries {
		data, ok := blobs[e.ArchivePath]
		if !ok {
			return nil, fmt.Errorf("missing blob in bundle: %s", e.ArchivePath)
		}
		if int64(len(data)) != e.SizeBytes {
			return nil, fmt.Errorf("size mismatch for %s: got %d want %d", e.Key, len(data), e.SizeBytes)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != e.SHA256 {
			return nil, fmt.Errorf("sha256 mismatch for %s", e.Key)
		}
	}
	return manifest, nil
}

// Restore verifies the .hcb bundle and imports all artifacts into the local HAMCACHE store offline.
func Restore(store *storage.Store, bundlePath string) (*Manifest, int, error) {
	manifest, blobs, err := readBundle(bundlePath)
	if err != nil {
		return nil, 0, err
	}

	restored := 0
	for _, e := range manifest.Entries {
		data, ok := blobs[e.ArchivePath]
		if !ok {
			return nil, restored, fmt.Errorf("missing blob in bundle: %s", e.ArchivePath)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != e.SHA256 {
			return nil, restored, fmt.Errorf("sha256 mismatch for %s", e.Key)
		}
		if _, err := store.Put(e.Key, e.Ecosystem, e.Name, e.Version, e.ContentType, bytes.NewReader(data)); err != nil {
			return nil, restored, err
		}
		restored++
	}
	return manifest, restored, nil
}

func readBundle(bundlePath string) (*Manifest, map[string][]byte, error) {
	f, err := os.Open(bundlePath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid bundle gzip: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	var manifest *Manifest
	blobs := make(map[string][]byte)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read tar entry: %w", err)
		}
		cleanName, err := security.SanitizeRelPath(hdr.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("unsafe bundle path %q: %w", hdr.Name, err)
		}
		if hdr.Size > 512*1024*1024 {
			return nil, nil, security.ErrSizeExceeded
		}
		data, err := io.ReadAll(io.LimitReader(tr, 512*1024*1024+1))
		if err != nil {
			return nil, nil, err
		}
		if int64(len(data)) > 512*1024*1024 {
			return nil, nil, security.ErrSizeExceeded
		}

		if cleanName == "manifest.json" {
			var m Manifest
			if err := json.Unmarshal(data, &m); err != nil {
				return nil, nil, fmt.Errorf("invalid manifest.json: %w", err)
			}
			if m.FormatVersion != FormatVersion {
				return nil, nil, fmt.Errorf("unsupported bundle format: %s", m.FormatVersion)
			}
			manifest = &m
		} else if strings.HasPrefix(cleanName, "blobs/") {
			blobs[cleanName] = data
		}
	}

	if manifest == nil {
		return nil, nil, errors.New("bundle missing manifest.json")
	}
	return manifest, blobs, nil
}
