//go:build windows

package main

import "os/exec"

func grupoProprio(cmd *exec.Cmd) {}

func matarGrupo(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
