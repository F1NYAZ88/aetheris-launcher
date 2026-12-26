package launcher

import (
	"context"
	"testing"
	"time"
)

func TestStopBeforeRestart(t *testing.T) {
	exited := false
	game, err := spawnMinecraft("/bin/sleep", []string{"30"}, t.TempDir(), false, func(string) {}, func(int, string) { exited = true })
	if err != nil {
		t.Fatal(err)
	}
	defer game.Kill()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := game.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if !exited {
		t.Fatal("exit pending")
	}
}
