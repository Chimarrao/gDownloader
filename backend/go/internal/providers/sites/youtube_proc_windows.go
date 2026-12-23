//go:build windows

package sites

import (
	"fmt"
	"os/exec"
	"time"
)

// killWhenCancelled faz o cancelamento do contexto encerrar o yt-dlp e os processos que ele
// abriu (o ffmpeg da mescla), com "taskkill /T" (a árvore inteira).
func killWhenCancelled(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return exec.Command("taskkill", "/T", "/F", "/PID", fmt.Sprint(cmd.Process.Pid)).Run()
	}
	cmd.WaitDelay = 5 * time.Second
}

// sweepGroup não faz nada no Windows: o taskkill /T já encerra a árvore inteira.
func sweepGroup(cmd *exec.Cmd) {}
