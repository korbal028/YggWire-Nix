package driver

import (
	"bytes"
	"context"
	_ "embed"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

//go:embed wintun.zip
var bundled []byte

func Ensure(ctx context.Context, dir string, progress func(string)) (string, error) {
	dir = filepath.Join(dir, "driver-0.14.1-amd64")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	archive := bundled
	if len(archive) == 0 {
		archive, _ = os.ReadFile(filepath.Join(dir, "wintun.zip"))
		if _, _, err := Extract(archive); err != nil {
			if exe, err := os.Executable(); err == nil {
				candidate, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "wintun-0.14.1.zip"))
				if _, _, err := Extract(candidate); err == nil {
					archive = candidate
				}
			}
		}
		if _, _, e := Extract(archive); e != nil {
			archive, e = download(ctx, &http.Client{Timeout: 45 * time.Second}, progress)
			if e != nil {
				return "", e
			}
		}
	}
	dll, license, e := Extract(archive)
	if e != nil {
		return "", e
	}
	for name, data := range map[string][]byte{"wintun.dll": dll, "LICENSE.txt": license, "wintun.zip": archive} {
		path := filepath.Join(dir, name)
		old, _ := os.ReadFile(path)
		if bytes.Equal(old, data) {
			continue
		}
		if e = os.WriteFile(path, data, 0600); e != nil {
			return "", e
		}
	}
	return filepath.Join(dir, "wintun.dll"), nil
}
