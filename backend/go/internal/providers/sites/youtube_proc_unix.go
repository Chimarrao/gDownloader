//go:build !windows

package sites

import (
	"os/exec"
	"syscall"
	"time"
)

// killWhenCancelled faz o cancelamento do contexto encerrar o yt-dlp E os processos que ele
// abriu (o ffmpeg da mescla): o yt-dlp vira líder de um grupo e o grupo inteiro recebe o sinal.
// Sem isso, pausar durante a mescla deixaria o ffmpeg rodando e gravando no disco.
func killWhenCancelled(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		err := syscall.Kill(-pid, syscall.SIGKILL)
		// Um processo criado no instante do primeiro sinal escapa dele e seguraria a saída do
		// yt-dlp aberta: o segundo sinal, logo depois, pega quem escapou.
		time.AfterFunc(200*time.Millisecond, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		return err
	}
	cmd.WaitDelay = 5 * time.Second
}

// sweepGroup encerra o que sobrou do grupo do yt-dlp depois que ele terminou: um processo que o
// ffmpeg ou o shell abriu no mesmo instante do cancelamento pode escapar do primeiro sinal.
func sweepGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
