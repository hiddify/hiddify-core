package grpcweb

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// coreFiles serves the files of the core's workdir to the app in the browser (--web-root, or `flutter run`): the
// browser has no files, and the app's are the core's, the same ones the paths it gives the core
// name. Every path is taken inside root, whatever it says ("/etc/x" is root/etc/x).
//
//	GET  ?op=stat&path=P              {"type":"file"|"directory"|"notFound","size":n,"modified":ms}
//	GET  ?op=read&path=P              the bytes (404 when missing)
//	GET  ?op=list&path=P&recursive=1  [{"path":P2,"type":...}] (paths as the caller named them)
//	POST ?op=write&path=P&append=1    the body is written (folders made)
//	POST ?op=mkdir&path=P             folders made
//	POST ?op=delete&path=P&recursive=1
//	POST ?op=rename&path=P&to=Q
func coreFiles(root string) http.Handler {
	in := func(p string) string {
		return filepath.Join(root, filepath.FromSlash(filepath.Clean("/"+filepath.ToSlash(p))))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		name := q.Get("path")
		p := in(name)
		fail := func(err error) {
			code := http.StatusInternalServerError
			if errors.Is(err, fs.ErrNotExist) {
				code = http.StatusNotFound
			}
			http.Error(w, err.Error(), code)
		}
		post := r.Method == http.MethodPost || r.Method == http.MethodPut
		switch op := q.Get("op"); {
		case op == "stat":
			fi, err := os.Stat(p)
			res := map[string]any{"type": "notFound"}
			if err == nil {
				res = map[string]any{"type": kind(fi), "size": fi.Size(), "modified": fi.ModTime().UnixMilli()}
			}
			writeJSON(w, res)
		case op == "read":
			b, err := os.ReadFile(p)
			if err != nil {
				fail(err)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(b)
		case op == "list":
			var out []map[string]string
			base := strings.TrimSuffix(filepath.ToSlash(name), "/")
			err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
				if err != nil || path == p {
					return err
				}
				rel, _ := filepath.Rel(p, path)
				t := "file"
				if d.IsDir() {
					t = "directory"
				}
				out = append(out, map[string]string{"path": base + "/" + filepath.ToSlash(rel), "type": t})
				if d.IsDir() && q.Get("recursive") != "1" {
					return filepath.SkipDir
				}
				return nil
			})
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, out)
		case op == "write" && post:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				fail(err)
				return
			}
			flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			if q.Get("append") == "1" {
				flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
			}
			f, err := os.OpenFile(p, flags, 0o644)
			if err != nil {
				fail(err)
				return
			}
			_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 64<<20))
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case op == "mkdir" && post:
			if err := os.MkdirAll(p, 0o755); err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case op == "delete" && post:
			if p == root {
				http.Error(w, "the workdir itself stays", http.StatusForbidden)
				return
			}
			var err error
			if q.Get("recursive") == "1" {
				err = os.RemoveAll(p)
			} else {
				err = os.Remove(p)
			}
			if err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case op == "rename" && post:
			if err := os.Rename(p, in(q.Get("to"))); err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unknown op", http.StatusBadRequest)
		}
	})
}

func kind(fi fs.FileInfo) string {
	if fi.IsDir() {
		return "directory"
	}
	return "file"
}
