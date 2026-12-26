// Package updater installs stable amd64 releases from the project repository.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"aetheris-launcher/internal/buildinfo"
)

const (
	Version    = buildinfo.Version
	GitHubRepo = "F1NYAZ88/aetheris-launcher"
	maxSize    = 64 << 20
)

var client = &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 4 || u.Scheme != "https" || u.User != nil || !(u.Host == "github.com" || strings.HasSuffix(u.Host, ".githubusercontent.com")) {
		return errors.New("неожиданное перенаправление GitHub")
	}
	return nil
}}

// Only accept canonical stable versions. Never interpolate unchecked tags into paths.
func newer(v, current string) bool {
	parse := func(s string) ([3]uint64, bool) {
		var out [3]uint64
		parts := strings.Split(s, ".")
		if len(parts) != 3 {
			return out, false
		}
		for i, p := range parts {
			n, err := strconv.ParseUint(p, 10, 64)
			if err != nil || strconv.FormatUint(n, 10) != p {
				return out, false
			}
			out[i] = n
		}
		return out, true
	}
	a, ok := parse(v)
	b, valid := parse(current)
	if !ok || !valid {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Aetheris/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("не удалось подключиться к GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub вернул HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("слишком большой файл релиза")
	}
	return b, err
}

func assetName(osName, v string) string {
	switch osName {
	case "linux":
		return "aetheris"
	case "windows":
		return "Aetheris-" + v + "-portable.exe"
	}
	return ""
}

func Check(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	data, err := get(ctx, "https://api.github.com/repos/"+GitHubRepo+"/releases/latest", 1<<20)
	if err != nil {
		return "", err
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct{ Name string }
	}
	if err = json.Unmarshal(data, &release); err != nil {
		return "", err
	}
	v := strings.TrimPrefix(release.Tag, "v")
	if release.Tag != "v"+v || release.Draft || release.Prerelease || !newer(v, Version) || runtime.GOARCH != "amd64" {
		return "", nil
	}
	file := assetName(runtime.GOOS, v)
	binary, sums := false, false
	for _, a := range release.Assets {
		binary = binary || a.Name == file
		sums = sums || a.Name == "SHA256SUMS.txt"
	}
	if file == "" || !binary || !sums {
		return "", nil
	}
	return v, nil
}

func checksum(manifest []byte, name string) (string, error) {
	var sum string
	for _, line := range strings.Split(string(manifest), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || strings.TrimPrefix(strings.TrimPrefix(f[1], "*"), "./") != name {
			continue
		}
		hash, err := hex.DecodeString(f[0])
		if err != nil || len(hash) != sha256.Size || sum != "" {
			return "", errors.New("некорректная запись SHA-256")
		}
		sum = hex.EncodeToString(hash)
	}
	if sum == "" {
		return "", errors.New("нет SHA-256 для файла обновления")
	}
	return sum, nil
}

func Install(ctx context.Context, version string) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return install(ctx, version, path)
}
func install(ctx context.Context, version, path string) error {
	v, err := Check(ctx)
	if err != nil {
		return err
	}
	if v == "" || v != version {
		return errors.New("релиз изменился, проверьте обновления заново")
	}
	base := "https://github.com/" + GitHubRepo + "/releases/download/v" + v + "/"
	file := assetName(runtime.GOOS, v)
	manifest, err := get(ctx, base+"SHA256SUMS.txt", 1<<20)
	if err != nil {
		return err
	}
	sum, err := checksum(manifest, file)
	if err != nil {
		return err
	}
	data, err := get(ctx, base+file, maxSize)
	if err != nil {
		return err
	}
	if len(data) == 0 || fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
		return errors.New("SHA-256 обновления не совпадает")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".aetheris-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return errors.New("нет прав на обновление папки установки (для .deb обновите пакет через apt)")
		}
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(0755)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return replace(tmp.Name(), path, sum)
}
