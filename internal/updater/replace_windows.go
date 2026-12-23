package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

func replace(tmp, path, sum string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, path+".new"); err != nil {
		return err
	}
	// Keep user-controlled paths out of the script. Recheck the staged file
	// after waiting, since the current process may remain open for hours.
	const script = `
 $ErrorActionPreference='Stop'
 $exe=$env:AETHERIS_TARGET
 $file=$exe+'.new'
 $launcher=Get-Process -Id $env:AETHERIS_PID -ErrorAction SilentlyContinue
 if ($launcher) { $launcher.WaitForExit() }
 if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $env:AETHERIS_SHA) { exit 1 }
 $backup=$exe+'.'+[IO.Path]::GetRandomFileName()
 [IO.File]::Replace($file,$exe,$backup)
 [IO.File]::Delete($backup)
 `
	cmd := exec.Command(filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "AETHERIS_TARGET="+path, "AETHERIS_PID="+strconv.Itoa(os.Getpid()), "AETHERIS_SHA="+sum)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err = cmd.Start(); err != nil {
		os.Remove(path + ".new")
		return err
	}
	return cmd.Process.Release()
}
