package downloader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBatchReportsOrderedProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cached")
	if err := os.WriteFile(path, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	tasks := make([]DownloadTask, 200)
	for i := range tasks {
		tasks[i].DestPath = path
	}
	count := 0
	err := DownloadBatch(t.Context(), tasks, 6, func(p BatchProgress) {
		count++
		if p.Completed != count || p.Total != len(tasks) || p.Label != "cached" {
			t.Errorf("unexpected update %d: %+v", count, p)
		}
	})
	if err != nil || count != len(tasks) {
		t.Fatalf("got %d updates, error %v", count, err)
	}
}

func TestBatchDoesNotReportSuccessOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := DownloadBatch(ctx, []DownloadTask{{DestPath: "unused"}}, 1, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestFileMatchesSHA1EmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if FileMatchesSHA1(path, "") {
		t.Fatal("0-byte file must not count as valid when SHA-1 is empty")
	}
}
