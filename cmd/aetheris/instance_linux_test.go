package main

import (
	"testing"
	"time"
)

func TestSingleInstance(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	activated := make(chan bool, 1)
	release, err := singleInstance(func() { activated <- true })
	if err != nil || release == nil {
		t.Fatal(err)
	}
	if again, err := singleInstance(nil); err != nil || again != nil {
		t.Fatalf("second instance: %v", err)
	}
	select {
	case <-activated:
	case <-time.After(time.Second):
		t.Fatal("no activation")
	}
	release()
	release, err = singleInstance(nil)
	if err != nil || release == nil {
		t.Fatal("lock not released", err)
	}
	release()
}
