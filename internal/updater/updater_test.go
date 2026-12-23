package updater

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVersionsAndChecksums(t *testing.T) {
	if !newer(Version, "1.0.0") {
		t.Fatal("release must be newer than the first updater build")
	}
	for _, s := range []string{Version, "1.0.0", "0.99.99", "1.01.0", "1.0.1-beta", "2.0.0/../", "18446744073709551616.0.0", "1.2"} {
		if newer(s, Version) {
			t.Fatal(s)
		}
	}
	if !newer("1.10.0", "1.9.9") || assetName("windows", "1.0.2") != "Aetheris-1.0.2-portable.exe" {
		t.Fatal("version")
	}
	line := strings.Repeat("a", 64) + " *aetheris\n"
	for _, s := range []string{line + line, "123 aetheris", line[:len(line)-1] + ".exe"} {
		if _, err := checksum([]byte(s), "aetheris"); err == nil {
			t.Fatal(s)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestAtomicInstall(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip()
	}
	old := client.Transport
	defer func() { client.Transport = old }()
	data := "corrupted"
	client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.String() {
		case "https://api.github.com/repos/" + GitHubRepo + "/releases/latest":
			body = `{"tag_name":"v1.1.0","assets":[{"name":"aetheris"},{"name":"SHA256SUMS.txt"}]}`
		case "https://github.com/" + GitHubRepo + "/releases/download/v1.1.0/SHA256SUMS.txt":
			body = fmt.Sprintf("%x  aetheris", sha256.Sum256([]byte("new")))
		case "https://github.com/" + GitHubRepo + "/releases/download/v1.1.0/aetheris":
			body = data
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	path := filepath.Join(t.TempDir(), "launcher")
	os.WriteFile(path, []byte("original"), 0755)
	if err := install(t.Context(), "1.1.0", path); err == nil {
		t.Fatal("accepted corrupt update")
	}
	if b, _ := os.ReadFile(path); string(b) != "original" {
		t.Fatal("original lost")
	}
	data = "new"
	if err := install(t.Context(), "1.1.0", path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != data {
		t.Fatal("not replaced")
	}
	if f, err := os.Stat(path); err != nil || f.Mode().Perm() != 0755 {
		t.Fatal("permissions")
	}
}
