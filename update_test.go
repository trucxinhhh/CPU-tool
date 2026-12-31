package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.0.1", "1.0.0", true}, {"1.10.0", "1.9.9", true}, {"2.0.0", "1.9.9", true},
		{"1.0.0", "1.0.0", false}, {"1.0.0", "1.0.1", false}, {"junk", "1.0.0", false}, {"1.0", "0.9.0", false}, {"1.0.0-rc1", "0.9.0", false},
	} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%q, %q) != %v", c.a, c.b, c.want)
		}
	}
}

func TestUpdate(t *testing.T) {
	body := []byte("new program")
	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v1.2.0","body":"Intro\n- Một\r\n* Hai","assets":[{"name":"other"},{"name":"CPU-tool.exe","browser_download_url":"%s/exe","digest":"sha256:%s","size":%d}]}`, srv.URL, digest, len(body))
	})
	mux.HandleFunc("/none", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"tag_name":"v1.2.0","assets":[]}`) })
	mux.HandleFunc("/exe", func(w http.ResponseWriter, _ *http.Request) { w.Write(body) })

	ctx := context.Background()
	r, err := latest(ctx, srv.URL+"/latest")
	if err != nil || r.Version != "1.2.0" || len(r.Notes) != 2 || r.Notes[0] != "Một" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := latest(ctx, srv.URL+"/none"); err == nil {
		t.Error("a release without the program must fail")
	}
	if _, err := latest(ctx, srv.URL+"/404"); err == nil {
		t.Error("404 must fail")
	}

	dir := t.TempDir()
	exe, fresh := filepath.Join(dir, "My tool.exe"), filepath.Join(dir, "My tool.exe.new")
	os.WriteFile(exe, []byte("old program"), 0o755)
	bad := r
	bad.SHA256 = digest[1:] + "0"
	if download(ctx, bad, fresh, func(int64) {}) == nil {
		t.Error("a wrong checksum must fail")
	}
	bad = r
	bad.Size--
	if download(ctx, bad, fresh, func(int64) {}) == nil {
		t.Error("a wrong size must fail")
	}
	if _, err := os.Stat(fresh); err == nil {
		t.Error("a failed download must not leave a file")
	}
	var done int64
	if err := download(ctx, r, fresh, func(n int64) { done = n }); err != nil || done != r.Size {
		t.Fatal(done, err)
	}
	if err := swap(exe, fresh); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new program" {
		t.Errorf("exe holds %q", b)
	}
	if swap(exe, fresh) == nil {
		t.Error("swap without a new file must fail")
	}
	if b, _ := os.ReadFile(exe); string(b) != "new program" {
		t.Error("a failed swap must restore the program")
	}
}
