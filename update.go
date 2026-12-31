package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed VERSION
var versionFile string

// These can be set at build time with -ldflags "-X main.testVersion=...", to try an update.
var (
	testVersion string
	releaseURL  = "https://api.github.com/repos/trucxinhhh/CPU-tool/releases/latest"
)

var version = cmp.Or(testVersion, strings.TrimSpace(versionFile))

const maxDownload = 100 << 20

// release is a published version with everything needed to install it.
type release struct {
	Version string
	Notes   []string // up to four short lines
	URL     string
	SHA256  string
	Size    int64
}

func parseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// newer reports whether a is a later version than b. Anything unreadable is never newer.
func newer(a, b string) bool {
	x, ok1 := parseVersion(a)
	y, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func notes(body string) (out []string) {
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "- ") && !strings.HasPrefix(l, "* ") {
			continue
		}
		if l = strings.TrimSpace(l[2:]); l != "" && len(out) < 4 {
			out = append(out, shorten(l, 60))
		}
	}
	return out
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "CPU-tool")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return res, nil
}

// latest asks GitHub for the newest published release.
func latest(ctx context.Context, url string) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := get(ctx, url)
	if err != nil {
		return release{}, err
	}
	defer res.Body.Close()
	var g struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&g); err != nil {
		return release{}, err
	}
	for _, a := range g.Assets {
		sum, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name == "CPU-tool.exe" && ok && len(sum) == 64 && a.Size > 0 && a.Size <= maxDownload {
			return release{strings.TrimPrefix(g.Tag, "v"), notes(g.Body), a.URL, strings.ToLower(sum), a.Size}, nil
		}
	}
	return release{}, errors.New("release has no usable CPU-tool.exe")
}

// download saves the release to path and keeps it only when size and checksum match.
func download(ctx context.Context, r release, path string, progress func(done int64)) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	res, err := get(ctx, r.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	h := sha256.New()
	buf := make([]byte, 64<<10)
	var done int64
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			if done += int64(n); done > r.Size {
				return errors.New("download is larger than announced")
			}
			h.Write(buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			progress(done)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if done != r.Size || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		return errors.New("checksum does not match")
	}
	return nil
}

// swap puts the file at fresh in the place of exe, keeping the name. Windows allows a
// running program to be renamed but not overwritten, so the old one moves aside first.
func swap(exe, fresh string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, exe); err != nil {
		return errors.Join(err, os.Rename(old, exe))
	}
	return nil
}
