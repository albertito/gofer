package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"blitiri.com.ar/go/gofer/config"
	"blitiri.com.ar/go/gofer/trace"
)

// put issues a PUT through handlePut and returns the response. ius, if not
// empty, is sent as the If-Unmodified-Since header.
func put(fs *FileSystem, path, body, ius string) *http.Response {
	req := httptest.NewRequest("PUT", "http://unused"+path,
		strings.NewReader(body))
	if ius != "" {
		req.Header.Set("If-Unmodified-Since", ius)
	}
	tr := trace.New("test", path)
	req = req.WithContext(trace.NewContext(req.Context(), tr))
	w := httptest.NewRecorder()
	handlePut(fs, w, req)
	return w.Result()
}

// TestPutLastModified checks that PUT returns a Last-Modified header, and that
// feeding it straight back as If-Unmodified-Since satisfies the precondition
// (rather than failing it). This is what lets a client chain writes without an
// extra round trip to learn the new validator.
func TestPutLastModified(t *testing.T) {
	root := t.TempDir()
	fs := NewFS(root, http.Dir(root), config.DirOpts{
		Put: map[string]bool{"/": true},
	})

	// Create the file; the response carries its Last-Modified.
	resp := put(fs, "/f.txt", "one", "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: status = %d, want 201", resp.StatusCode)
	}
	lm := resp.Header.Get("Last-Modified")
	if lm == "" {
		t.Fatal("create: no Last-Modified header")
	}

	// Replacing it with that exact validator must pass the precondition.
	resp = put(fs, "/f.txt", "two", lm)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("replace: status = %d, want 204 (validator did not "+
			"round-trip)", resp.StatusCode)
	}
}

// TestWriteSiblingPrefix checks that enabling PUT and DELETE on a prefix does
// not enable them on sibling paths that merely share its leading characters.
func TestWriteSiblingPrefix(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "public", "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := NewFS(root, http.Dir(root), config.DirOpts{
		Put:    map[string]bool{"/pub/": true},
		Delete: map[string]bool{"/pub/": true},
	})

	del := func(path string) *http.Response {
		req := httptest.NewRequest("DELETE", "http://unused"+path, nil)
		tr := trace.New("test", path)
		req = req.WithContext(trace.NewContext(req.Context(), tr))
		w := httptest.NewRecorder()
		handleDelete(fs, w, req)
		return w.Result()
	}

	// Siblings are rejected, and the existing file is left untouched.
	resp := put(fs, "/public/secret.txt", "overwritten", "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("PUT sibling: status = %d, want 405", resp.StatusCode)
	}
	resp = put(fs, "/pubfoo", "new", "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("PUT sibling file: status = %d, want 405", resp.StatusCode)
	}
	resp = del("/public/secret.txt")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE sibling: status = %d, want 405", resp.StatusCode)
	}
	if got, err := os.ReadFile(secret); err != nil || string(got) != "secret" {
		t.Errorf("sibling file changed: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "pubfoo")); err == nil {
		t.Errorf("PUT sibling created /pubfoo")
	}

	// The prefix itself still works.
	resp = put(fs, "/pub/f.txt", "one", "")
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("PUT in prefix: status = %d, want 201", resp.StatusCode)
	}
	resp = del("/pub/f.txt")
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE in prefix: status = %d, want 204", resp.StatusCode)
	}
}
