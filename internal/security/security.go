package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
)

var (
	ErrInvalidUpstream = errors.New("upstream URL rejected by SSRF guard")
	ErrPathTraversal   = errors.New("invalid path: traversal detected")
	ErrSizeExceeded    = errors.New("payload exceeds maximum allowed size")
	ErrUnauthorized    = errors.New("authentication required")
)

// IsLocalhostAddr returns true when the listen address binds strictly to loopback.
func IsLocalhostAddr(listenAddr string) bool {
	host, _, err := net.SplitHostPort(listenAddr)
	if err != nil {
		host = listenAddr
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateUpstreamURL protects against SSRF by blocking private, link-local,
// multicast, unspecified, and loopback targets unless allowLoopback is true (for local tests).
func ValidateUpstreamURL(raw string, allowLoopback bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("%w: malformed URL", ErrInvalidUpstream)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrInvalidUpstream, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: empty hostname", ErrInvalidUpstream)
	}
	if strings.EqualFold(host, "metadata.google.internal") {
		return nil, fmt.Errorf("%w: metadata host blocked", ErrInvalidUpstream)
	}

	if ip := net.ParseIP(host); ip != nil {
		if err := checkIP(ip, allowLoopback); err != nil {
			return nil, err
		}
		return u, nil
	}

	if strings.EqualFold(host, "localhost") {
		if !allowLoopback {
			return nil, fmt.Errorf("%w: localhost blocked", ErrInvalidUpstream)
		}
		return u, nil
	}

	ips, err := net.LookupIP(host)
	if err == nil {
		for _, ip := range ips {
			if err := checkIP(ip, allowLoopback); err != nil {
				return nil, err
			}
		}
	}
	return u, nil
}

func checkIP(ip net.IP, allowLoopback bool) error {
	if ip.IsLoopback() {
		if allowLoopback {
			return nil
		}
		return fmt.Errorf("%w: loopback IP %s blocked", ErrInvalidUpstream, ip.String())
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("%w: non-public IP %s blocked", ErrInvalidUpstream, ip.String())
	}
	return nil
}

// SanitizeRelPath validates a relative URL/bundle path and rejects traversal attempts.
func SanitizeRelPath(p string) (string, error) {
	if p == "" {
		return "", ErrPathTraversal
	}
	if strings.ContainsRune(p, '\x00') || strings.Contains(p, "\\") {
		return "", ErrPathTraversal
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", ErrPathTraversal
		}
	}
	cleaned := path.Clean("/" + p)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", ErrPathTraversal
	}
	return cleaned, nil
}

// GenerateToken creates a cryptographically random access token and returns (plaintext, sha256Hash).
// Only the hash should ever be persisted.
func GenerateToken() (string, string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain := "hc_" + hex.EncodeToString(buf)
	return plain, HashToken(plain), nil
}

// HashToken hashes an access token using SHA-256.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeTokenMatch verifies a presented token against a stored SHA-256 hex digest.
func ConstantTimeTokenMatch(presented, storedHash string) bool {
	if presented == "" || storedHash == "" {
		return false
	}
	h := HashToken(presented)
	return subtle.ConstantTimeCompare([]byte(h), []byte(storedHash)) == 1
}

// ExtractBearerOrBasicToken extracts an access token from Authorization Bearer, Basic password/username, or X-Hamcache-Token.
func ExtractBearerOrBasicToken(r *http.Request) string {
	if tok := strings.TrimSpace(r.Header.Get("X-Hamcache-Token")); tok != "" {
		return tok
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if _, pass, ok := r.BasicAuth(); ok {
		if pass != "" {
			return pass
		}
	}
	return ""
}

// LimitedReader wraps io.ReadCloser with a strict byte limit.
func LimitedReader(rc io.ReadCloser, maxBytes int64) io.ReadCloser {
	if maxBytes <= 0 {
		return rc
	}
	return &cappedReadCloser{
		rc:  rc,
		lim: maxBytes,
	}
}

type cappedReadCloser struct {
	rc   io.ReadCloser
	lim  int64
	read int64
}

func (c *cappedReadCloser) Read(p []byte) (int, error) {
	if c.read >= c.lim {
		// Probe 1 more byte to distinguish exact fit from overflow.
		var probe [1]byte
		n, err := c.rc.Read(probe[:])
		if n > 0 {
			return 0, ErrSizeExceeded
		}
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	rem := c.lim - c.read
	if int64(len(p)) > rem {
		p = p[:rem]
	}
	n, err := c.rc.Read(p)
	c.read += int64(n)
	return n, err
}

func (c *cappedReadCloser) Close() error {
	return c.rc.Close()
}
