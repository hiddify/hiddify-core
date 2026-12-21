package grpcweb

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// webApp serves the app's web build in root: index.html for "/" and for any path it does not
// have (the app routes itself). The build is large (main.dart.js is several MB), so text is sent
// gzipped to a browser that takes it, compressed once per file and kept; every answer is
// revalidated (no-cache), so a new build is seen on the next load.
func webApp(root string) http.Handler {
	z := &gzipped{files: map[string]gzFile{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		p := filepath.Join(root, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			p = filepath.Join(root, "index.html")
			if fi, err = os.Stat(p); err != nil {
				http.NotFound(w, r)
				return
			}
		}
		if !compressible(p) || !acceptsGzip(r) {
			http.ServeFile(w, r, p)
			return
		}
		gz, err := z.get(p, fi)
		if err != nil {
			http.ServeFile(w, r, p)
			return
		}
		h := w.Header()
		h.Add("Vary", "Accept-Encoding")
		h.Set("Content-Encoding", "gzip")
		if t := mime.TypeByExtension(filepath.Ext(p)); t != "" {
			h.Set("Content-Type", t)
		} else {
			h.Set("Content-Type", "application/octet-stream")
		}
		h.Set("ETag", fmt.Sprintf(`"%x-%x-gz"`, fi.ModTime().UnixNano(), fi.Size()))
		r.Header.Del("Range") // a range of the gzipped bytes means nothing to the browser
		http.ServeContent(w, r, "", fi.ModTime(), bytes.NewReader(gz))
	})
}

// compressible is a file whose type gzip makes smaller (not images or fonts packed already).
func compressible(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".js", ".mjs", ".html", ".css", ".json", ".wasm", ".svg", ".otf", ".ttf", ".txt", ".map", ".frag":
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, e := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		e, q, _ := strings.Cut(strings.TrimSpace(e), ";")
		if strings.EqualFold(strings.TrimSpace(e), "gzip") && strings.ReplaceAll(strings.TrimSpace(q), " ", "") != "q=0" {
			return true
		}
	}
	return false
}

type gzFile struct {
	mod  time.Time
	size int64
	gz   []byte
}

// gzipped keeps each file's gzipped bytes, made again when the file changed.
type gzipped struct {
	mu    sync.Mutex
	files map[string]gzFile
}

func (z *gzipped) get(p string, fi os.FileInfo) ([]byte, error) {
	z.mu.Lock()
	defer z.mu.Unlock() // one file at a time: a page load asks for each once
	if f, ok := z.files[p]; ok && f.mod.Equal(fi.ModTime()) && f.size == fi.Size() {
		return f.gz, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(b)
	if err := zw.Close(); err != nil {
		return nil, err
	}
	z.files[p] = gzFile{mod: fi.ModTime(), size: fi.Size(), gz: buf.Bytes()}
	return buf.Bytes(), nil
}
