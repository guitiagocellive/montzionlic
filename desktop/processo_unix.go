//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// grupoProprio: o navegador roda num grupo de processos só dele, para ser encerrado inteiro (com os processos
// auxiliares), sem deixar nada rodando.
func grupoProprio(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func matarGrupo(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
