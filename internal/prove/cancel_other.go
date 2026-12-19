//go:build !unix

package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

func cancelTree(cmd *exec.Cmd) {
	cmd.WaitDelay = time.Second
	if runtime.GOOS != "windows" {
		return
	}
	cmd.Cancel = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		root := os.Getenv("SystemRoot")
		if filepath.IsAbs(root) {
			kill := filepath.Join(root, "System32", "taskkill.exe")
			if exec.CommandContext(ctx, kill, "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run() == nil {
				return nil
			}
		}
		return cmd.Process.Kill()
	}
}
