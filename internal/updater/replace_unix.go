//go:build !windows

package updater

import "os"

func replace(tmp, path, sum string) error { return os.Rename(tmp, path) }
