package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"aetheris-launcher/internal/buildinfo"
	"aetheris-launcher/internal/downloader"
)

const (
	injectorURL      = "https://authlib-injector.yushi.moe/artifact/56/authlib-injector-1.2.8.jar"
	injectorSHA256   = "9c7f4343e6c82034958ffb48c14a2cb0c85928be7283103ce17da00c6d5a7b10"
	maxInjectorBytes = 8 << 20
)

// EnsureInjector pins the build and digest together. Never trust a checksum
// downloaded alongside an executable at launch time.
func EnsureInjector(ctx context.Context, gameDir string) (string, error) {
	path, err := filepath.Abs(filepath.Join(gameDir, "aetheris", "authlib-injector.jar"))
	if err != nil {
		return "", err
	}
	if err = ensureAgent(ctx, downloader.Client, path, injectorSHA256); err != nil {
		return "", err
	}
	return path, nil
}

func ensureAgent(ctx context.Context, client *http.Client, path, digest string) error {
	if f, err := os.Open(path); err == nil {
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(f, maxInjectorBytes+1))
		f.Close()
		if err == nil && n <= maxInjectorBytes && hex.EncodeToString(h.Sum(nil)) == digest {
			return nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, injectorURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("загрузка authlib-injector: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("authlib-injector: HTTP %d", resp.StatusCode)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agent-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxInjectorBytes+1))
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxInjectorBytes || hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("SHA-256 authlib-injector не совпадает, запуск отменён")
	}
	return os.Rename(tmp.Name(), path)
}
