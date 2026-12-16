//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
)

// instalarAtualizacao (Windows): roda o instalador baixado. Ele fecha esta janela do Montzion, instala a versão nova
// por cima (configurações e login continuam) e abre de novo.
func instalarAtualizacao(instalador, nova string) error {
	cmd := exec.Command(instalador)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("não consegui abrir o instalador da versão %s: %v", nova, err)
	}
	registrarLog("atualização: instalador da versão %s aberto", nova)
	return nil
}
