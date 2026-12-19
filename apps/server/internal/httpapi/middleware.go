package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/apierr"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (s *statusRecorder) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// chain applies middleware outermost-first.
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// requestLog assigns a request id and logs method, route, status and latency.
// Query strings are not logged (they may carry share tokens in the future).
func requestLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := newRequestID()
			w.Header().Set("X-Request-Id", id)
			rec := &statusRecorder{ResponseWriter: w}
			start := time.Now()
			next.ServeHTTP(rec, r)
			log.Info("http", "rid", id, "method", r.Method, "path", r.URL.Path, "status", rec.status,
				"bytes", rec.bytes, "ms", time.Since(start).Milliseconds(), "remote", remoteIP(r))
		})
	}
}

// recoverer turns panics into 500 responses without leaking internals.
func recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					if v == http.ErrAbortHandler {
						panic(v)
					}
					log.Error("panic in handler", "panic", v, "stack", string(debug.Stack()))
					apierr.Write(w, r, http.StatusInternalServerError, apierr.Internal, "internal error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// securityHeaders sets conservative response headers.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// isUploadChunk reports a binary upload chunk (ADR-0016): the only request
// that may carry a body other than JSON.
func isUploadChunk(r *http.Request) bool {
	if r.Method != http.MethodPut {
		return false
	}
	for _, p := range []string{uploadsPrefix, dropUploadsPrefix} {
		if strings.HasPrefix(r.URL.Path, p) && !strings.Contains(strings.TrimPrefix(r.URL.Path, p), "/") {
			return true
		}
	}
	// PUT /api/v1/vault/files/{id}/content (ADR-0033)
	id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, vaultFilesPrefix), "/content")
	return ok && strings.HasPrefix(r.URL.Path, vaultFilesPrefix) && id != "" && !strings.Contains(id, "/")
}

const (
	uploadsPrefix     = "/api/v1/files/uploads/"
	dropUploadsPrefix = "/api/v1/drop/uploads/" // file request links (ADR-0031)
	vaultFilesPrefix  = "/api/v1/vault/files/"  // vault (ADR-0033)
)

// limitBody caps request bodies. Upload chunks get files.MaxChunk instead,
// whatever the profile limit, and are streamed to disk, never buffered.
func limitBody(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			maxBytes := maxBytes
			if isUploadChunk(r) {
				maxBytes = files.MaxChunk
			}
			if r.ContentLength > maxBytes {
				apierr.Write(w, r, http.StatusRequestEntityTooLarge, apierr.PayloadTooLarge, "request body too large")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}

// csrfGuard rejects state-changing requests that a third-party web page could
// forge: they must carry a JSON content type (which forces a CORS preflight
// the server never approves) and must not come from a cross-site context.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			apierr.Write(w, r, http.StatusForbidden, apierr.CSRFRejected, "cross-site request rejected")
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r) {
			apierr.Write(w, r, http.StatusForbidden, apierr.CSRFRejected, "cross-origin request rejected")
			return
		}
		if r.ContentLength != 0 || r.Header.Get("Content-Type") != "" {
			ct := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
			// application/octet-stream is not CORS-safelisted either, so a
			// chunk PUT still needs the preflight the server never approves.
			if ct != "application/json" && !(ct == "application/octet-stream" && isUploadChunk(r)) {
				apierr.Write(w, r, http.StatusUnsupportedMediaType, apierr.UnsupportedMedia, "Content-Type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(origin string, r *http.Request) bool {
	return strings.EqualFold(origin, "https://"+r.Host)
}

// remoteIP returns the TCP peer address. X-Forwarded-For is never believed.
// The one exception is a tunnel connector running on this same PC
// (cloudflared, ADR-0021): when a public URL is configured and the peer is
// loopback, CF-Connecting-IP carries the visitor's address. A remote client
// cannot forge it: its own peer address is never loopback.
func remoteIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if trustTunnelHeader.Load() {
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			if v := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); v != nil {
				return v.String()
			}
		}
	}
	return h
}
