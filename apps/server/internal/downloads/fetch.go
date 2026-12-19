package downloads

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/files"
	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Job error codes (stable; the panel translates them).
const (
	codeBlocked   = "blocked"
	codeHTTP      = "http_status"
	codeNetwork   = "network"
	codeStalled   = "stalled"
	codeTooLarge  = "too_large"
	codeHash      = "hash_mismatch"
	codeNoSpace   = "no_space"
	codeStorage   = "storage"
	codeRedirects = "redirects"
	codeAccess    = "access"
	codeInternal  = "internal"
)

// failure is a classified attempt error.
type failure struct {
	code, detail string
	transient    bool
}

func (f *failure) Error() string { return f.code + ": " + f.detail }

var errStalled = errors.New("no data received for too long")

func classify(err error) *failure {
	var f *failure
	if errors.As(err, &f) {
		return f
	}
	switch {
	case errors.Is(err, errStalled):
		return &failure{codeStalled, "", true}
	case errors.Is(err, files.ErrHashMismatch):
		return &failure{codeHash, "", false}
	case errors.Is(err, files.ErrDiskFull), errors.Is(err, files.ErrAreaQuota), errors.Is(err, files.ErrUserQuota):
		return &failure{codeNoSpace, err.Error(), false}
	case errors.Is(err, files.ErrAccessDenied), errors.Is(err, files.ErrNotFound), errors.Is(err, files.ErrNotDirectory):
		return &failure{codeAccess, "", false}
	case errors.Is(err, storage.ErrAreaUnavailable):
		return &failure{codeStorage, "", true}
	case errors.Is(err, errTooManyRedirects):
		return &failure{codeRedirects, "", false}
	case errors.Is(err, ErrInvalidURL), errors.Is(err, errDowngrade):
		return &failure{codeBlocked, err.Error(), false}
	}
	if be, ok := blockedIn(err); ok {
		return &failure{codeBlocked, be.Addr, false}
	}
	if errors.Is(err, files.ErrUploadBusy) || errors.Is(err, io.ErrUnexpectedEOF) || isNetErr(err) {
		return &failure{codeNetwork, truncate(err.Error(), 300), true}
	}
	return &failure{codeInternal, truncate(err.Error(), 300), true}
}

func isNetErr(err error) bool {
	var ue *url.Error
	if errors.As(err, &ue) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "connection") || strings.Contains(s, "timeout") || strings.Contains(s, "EOF") ||
		strings.Contains(s, "tls") || strings.Contains(s, "stream error")
}

// counter counts bytes read, throttles to the job's limit and feeds the
// stall watchdog and the speed estimate.
type counter struct {
	ctx      context.Context
	r        io.Reader
	j        *job
	last     *atomic.Int64 // unix nanos of the last byte
	winStart time.Time
	winBytes int64
	winLimit int64
}

func (c *counter) Read(p []byte) (int, error) {
	limit := c.j.limit.Load()
	if limit != c.winLimit { // limit changed: restart the window
		c.winLimit, c.winStart, c.winBytes = limit, time.Now(), 0
	}
	if limit > 0 && int64(len(p)) > max(limit/4, 1024) {
		p = p[:max(limit/4, 1024)]
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.last.Store(time.Now().UnixNano())
		c.j.received.Add(int64(n))
		c.winBytes += int64(n)
		if limit > 0 {
			want := time.Duration(float64(c.winBytes) / float64(limit) * float64(time.Second))
			if ahead := want - time.Since(c.winStart); ahead > 0 {
				if e := sleepCtx(c.ctx, ahead); e != nil {
					return n, e
				}
				c.last.Store(time.Now().UnixNano())
			}
		}
	}
	return n, err
}

// fetch performs one attempt; it returns the name the file got.
func (s *Service) fetch(ctx context.Context, d *Download, j *job) (string, error) {
	owner, err := s.owner(ctx, d.UserID, false)
	if err != nil {
		return "", &failure{codeAccess, "", false}
	}
	var up *files.Upload
	if d.uploadID != nil {
		up, _ = s.Files.GetUpload(ctx, owner, *d.uploadID) // gone (expired): start over
	}
	rctx, cancelReq := context.WithCancelCause(ctx)
	defer cancelReq(nil)
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	go func() { // stall watchdog and speed estimate
		t := time.NewTicker(time.Second)
		defer t.Stop()
		prev, prevAt := j.received.Load(), time.Now()
		for {
			select {
			case <-rctx.Done():
				j.rate.Store(0)
				return
			case at := <-t.C:
				r := j.received.Load()
				if el := at.Sub(prevAt).Seconds(); el > 0 {
					j.rate.Store(int64(float64(r-prev) / el))
				}
				prev, prevAt = r, at
				if time.Since(time.Unix(0, last.Load())) > stallTimeout {
					cancelReq(errStalled)
					return
				}
			}
		}
	}()
	wrap := func(err error) error {
		if c := context.Cause(rctx); c != nil && errors.Is(c, errStalled) {
			return errStalled
		}
		return err
	}

	req, err := http.NewRequestWithContext(rctx, http.MethodGet, d.URL, nil)
	if err != nil {
		return "", &failure{codeBlocked, "url", false}
	}
	req.Header.Set("User-Agent", "KB-CLOUD-Downloader/1.0")
	req.Header.Set("Accept-Encoding", "identity")
	resuming := up != nil && up.Received > 0 && d.validator != nil && *d.validator != ""
	if resuming {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(up.Received, 10)+"-")
		req.Header.Set("If-Range", *d.validator)
	}
	resp, err := s.newClient().Do(req)
	if err != nil {
		return "", wrap(err)
	}
	defer resp.Body.Close()

	var size int64 = -1
	switch {
	case resp.StatusCode == http.StatusPartialContent && resuming:
		start, total, ok := contentRange(resp.Header.Get("Content-Range"))
		if !ok || start != up.Received || total != up.Size {
			s.restart(ctx, owner, d)
			return "", &failure{codeNetwork, "the server changed the file; starting over", true}
		}
		size = total
	case resp.StatusCode == http.StatusOK:
		if up != nil { // no resume possible: start over
			s.restart(ctx, owner, d)
			up = nil
		}
		size = resp.ContentLength
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && resuming:
		s.restart(ctx, owner, d)
		return "", &failure{codeNetwork, "range refused; starting over", true}
	default:
		transient := resp.StatusCode >= 500 || resp.StatusCode == 408 || resp.StatusCode == 429
		return "", &failure{codeHTTP, strconv.Itoa(resp.StatusCode), transient}
	}
	j.received.Store(0)
	if up != nil {
		j.received.Store(up.Received)
	}
	body := &counter{ctx: rctx, r: resp.Body, j: j, last: &last}

	if size < 0 {
		return s.staged(rctx, owner, d, resp, body, wrap)
	}
	if up == nil {
		up, err = s.Files.CreateUpload(ctx, owner, files.NewUpload{
			AreaID: d.AreaID, Dir: d.Path, Name: pickName(d, resp), Size: size, SHA256: deref(d.SHA256),
			OnConflict: "rename", Modified: lastModified(resp), Kind: "download",
		})
		if err != nil {
			return "", err
		}
		_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=?, validator=?, size_bytes=?, received_bytes=0, updated_at=? WHERE id=?`,
			up.ID, validator(resp), size, now(), d.ID)
		d.uploadID = &up.ID
	}
	if err := s.stream(rctx, owner, d, up, body, wrap); err != nil {
		return "", err
	}
	res, err := s.Files.CompleteUpload(ctx, owner, up.ID, "rename")
	if err != nil {
		if errors.Is(err, files.ErrHashMismatch) {
			_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=NULL, validator=NULL WHERE id=?`, d.ID)
		}
		return "", err
	}
	return res.Entry.Name, nil
}

// stream sends the body to the upload session in chunks; every chunk is on
// disk (fsync) before the next one, so an interruption loses at most one.
func (s *Service) stream(ctx context.Context, owner files.Actor, d *Download, up *files.Upload, body io.Reader, wrap func(error) error) error {
	off, lastSave := up.Received, time.Now()
	for off < up.Size {
		n := min(chunkSize, up.Size-off)
		u, err := s.Files.PutChunk(ctx, owner, up.ID, off, n, io.LimitReader(body, n))
		if err != nil {
			return wrap(err)
		}
		off = u.Received
		if time.Since(lastSave) >= progressPersist || off == up.Size {
			_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET received_bytes=?, updated_at=? WHERE id=?`, off, now(), d.ID)
			lastSave = time.Now()
		}
	}
	// Anything past the declared length means the response was not what it said.
	var extra [1]byte
	if k, _ := io.ReadFull(body, extra[:]); k > 0 {
		return &failure{codeNetwork, "response longer than announced", true}
	}
	return nil
}

// staged handles a response without a length: it is written to the data
// directory (up to MaxUnknownSize) and then imported like an upload.
func (s *Service) staged(ctx context.Context, owner files.Actor, d *Download, resp *http.Response, body io.Reader, wrap func(error) error) (string, error) {
	dir := filepath.Join(s.DataDir, "cache", "downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp := filepath.Join(dir, d.ID+".part")
	defer os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(body, MaxUnknownSize+1))
	if err != nil {
		return "", wrap(err)
	}
	if n > MaxUnknownSize {
		return "", &failure{codeTooLarge, strconv.FormatInt(MaxUnknownSize, 10), false}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	up, err := s.Files.CreateUpload(ctx, owner, files.NewUpload{
		AreaID: d.AreaID, Dir: d.Path, Name: pickName(d, resp), Size: n, SHA256: deref(d.SHA256),
		OnConflict: "rename", Modified: lastModified(resp), Kind: "download",
	})
	if err != nil {
		return "", err
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=?, validator=NULL, size_bytes=?, updated_at=? WHERE id=?`, up.ID, n, now(), d.ID)
	d.uploadID = &up.ID
	if err := s.stream(ctx, owner, d, up, f, func(e error) error { return e }); err != nil {
		return "", err
	}
	res, err := s.Files.CompleteUpload(ctx, owner, up.ID, "rename")
	if err != nil {
		if errors.Is(err, files.ErrHashMismatch) {
			_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=NULL WHERE id=?`, d.ID)
		}
		return "", err
	}
	return res.Entry.Name, nil
}

// restart discards partial data that can no longer be continued.
func (s *Service) restart(ctx context.Context, owner files.Actor, d *Download) {
	if d.uploadID != nil {
		_ = s.Files.AbortUpload(ctx, owner, *d.uploadID)
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE downloads SET upload_id=NULL, validator=NULL, received_bytes=0 WHERE id=?`, d.ID)
	d.uploadID, d.validator = nil, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// contentRange parses "bytes start-end/total".
func contentRange(h string) (start, total int64, ok bool) {
	h = strings.TrimSpace(h)
	if !strings.HasPrefix(h, "bytes ") {
		return 0, 0, false
	}
	rng, tot, found := strings.Cut(h[6:], "/")
	a, _, found2 := strings.Cut(rng, "-")
	if !found || !found2 {
		return 0, 0, false
	}
	start, e1 := strconv.ParseInt(a, 10, 64)
	total, e2 := strconv.ParseInt(tot, 10, 64)
	return start, total, e1 == nil && e2 == nil && start >= 0 && total > start
}

// validator returns a strong ETag or Last-Modified, to resume only the same file.
func validator(resp *http.Response) any {
	if e := resp.Header.Get("ETag"); e != "" && !strings.HasPrefix(e, "W/") {
		return e
	}
	if lm := resp.Header.Get("Last-Modified"); lm != "" {
		return lm
	}
	return nil
}

func lastModified(resp *http.Response) string {
	if t, err := http.ParseTime(resp.Header.Get("Last-Modified")); err == nil && t.Before(time.Now().Add(24*time.Hour)) {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

// pickName chooses the file name: the one requested, else the server's
// (Content-Disposition), else the last part of the final URL, made valid.
func pickName(d *Download, resp *http.Response) string {
	if d.Name != "" {
		return d.Name
	}
	var cand string
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		cand = params["filename"]
	}
	if cand == "" && resp.Request != nil {
		if p, err := url.PathUnescape(resp.Request.URL.EscapedPath()); err == nil {
			cand = path.Base(p)
		}
	}
	return sanitizeName(cand)
}

func sanitizeName(n string) string {
	if i := strings.LastIndexAny(n, `/\`); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	n = strings.TrimLeft(strings.TrimSpace(n), ".")
	n = strings.TrimRight(n, ". ")
	if len(n) > 200 {
		ext := path.Ext(n)
		if len(ext) > 20 {
			ext = ""
		}
		n = truncate(n[:200-len(ext)], 200-len(ext))
		n = strings.TrimSuffix(n, "…") + ext
	}
	if n == "" || storage.ValidateName(n) != nil || strings.Contains(n, ".kbtmp-") {
		return "descarga"
	}
	return n
}
