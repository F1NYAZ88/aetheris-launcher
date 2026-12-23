package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// The lock survives a stale socket after an unclean exit. Only its owner
// removes that socket, before listening and again before unlocking.
func singleInstance(activate func()) (func(), error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			return nil, err
		}
	}
	dir := filepath.Join(base, "aetheris-launcher")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "activate.sock")
	f, err := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return nil, err
		}
		for range 30 {
			c, e := net.DialTimeout("unix", path, 100*time.Millisecond)
			if e == nil {
				c.Close()
				return nil, nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return nil, errors.New("не удалось активировать первое окно")
	}
	if info, e := os.Lstat(path); e == nil && info.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		f.Close()
		return nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
			activate()
		}
	}()
	return func() { ln.Close(); f.Close() }, nil
}
