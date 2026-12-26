package downloader

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aetheris-launcher/internal/buildinfo"
)

// Client is the shared HTTP client for artifact and metadata downloads.
// Use transport timeouts instead of a hard total Timeout so large files
// do not abort mid-body on slow connections.
var Client = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   8,
	},
}

// DownloadTask describes a single file download with optional SHA-1 check.
type DownloadTask struct {
	URL      string
	DestPath string
	SHA1     string
	Label    string
}

// BatchProgress reports completion counts across DownloadBatch.
type BatchProgress struct {
	Completed int
	Total     int
	Label     string
}

// ComputeSHA1 returns the lowercase hex SHA-1 digest of filePath.
func ComputeSHA1(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FileMatchesSHA1 reports whether filePath exists and matches expectedSha1 (if provided).
func FileMatchesSHA1(filePath, expectedSHA1 string) bool {
	st, err := os.Stat(filePath)
	if err != nil || st.IsDir() {
		return false
	}
	if expectedSHA1 == "" {
		return st.Size() > 0
	}
	actual, err := ComputeSHA1(filePath)
	if err != nil {
		return false
	}
	return strings.EqualFold(actual, expectedSHA1)
}

// DownloadFile downloads url to destPath atomically, verifying SHA-1 when expectedSHA1 is set.
func DownloadFile(ctx context.Context, url, destPath, expectedSHA1 string) (skipped bool, err error) {
	if FileMatchesSHA1(destPath, expectedSHA1) {
		return true, nil
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)

	resp, err := Client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("ошибка загрузки %s: HTTP %d", url, resp.StatusCode)
	}

	tmpPath := fmt.Sprintf("%s.tmp-%d-%d", destPath, os.Getpid(), time.Now().UnixNano())
	out, err := os.Create(tmpPath)
	if err != nil {
		return false, err
	}

	cleanupTmp := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	h := sha1.New()
	var writer io.Writer = out
	if expectedSHA1 != "" {
		writer = io.MultiWriter(out, h)
	}

	if _, err := io.Copy(writer, resp.Body); err != nil {
		cleanupTmp()
		return false, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}

	if expectedSHA1 != "" {
		actual := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(actual, expectedSHA1) {
			_ = os.Remove(tmpPath)
			return false, fmt.Errorf("поврежденный файл (SHA-1 не совпадает): %s", filepath.Base(destPath))
		}
	}

	if err := renameWithRetry(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return false, nil
}

func renameWithRetry(src, dst string) error {
	var err error
	for attempt := range 3 {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if attempt < 2 {
			time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
		}
	}
	return err
}

// DownloadBatch executes tasks concurrently and reports completions in order of arrival.
func DownloadBatch(ctx context.Context, tasks []DownloadTask, concurrency int, onProgress func(BatchProgress)) error {
	total := len(tasks)
	if total == 0 {
		if onProgress != nil {
			onProgress(BatchProgress{Completed: 0, Total: 0, Label: ""})
		}
		return nil
	}
	if concurrency <= 0 {
		concurrency = 6
	}
	if concurrency > total {
		concurrency = total
	}

	var nextIdx atomic.Int64
	var progressMu sync.Mutex
	completed := 0
	var errOnce sync.Once
	var firstErr error
	var wg sync.WaitGroup

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= total {
					return
				}
				if ctx.Err() != nil {
					return
				}
				task := tasks[idx]
				if _, err := DownloadFile(ctx, task.URL, task.DestPath, task.SHA1); err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				if onProgress != nil {
					label := task.Label
					if label == "" {
						label = filepath.Base(task.DestPath)
					}
					progressMu.Lock()
					completed++
					onProgress(BatchProgress{Completed: completed, Total: total, Label: label})
					progressMu.Unlock()
				}
			}
		}()
	}

	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}
