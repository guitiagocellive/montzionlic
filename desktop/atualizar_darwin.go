//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// reiniciarAplicativo fecha o Montzion aberto (definido por rodarFundo).
var reiniciarAplicativo func()

// instalarAtualizacao (Mac): descompacta o Montzion.app novo ao lado do atual, confere versão e assinatura, troca os
// dois (o antigo é apagado) e abre o novo assim que este fechar.
func instalarAtualizacao(zip, nova string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if !strings.HasSuffix(app, ".app") {
		return errors.New("não achei o Montzion.app instalado; baixe pelo botão de download")
	}
	pai := filepath.Dir(app)
	novo, err := os.MkdirTemp(pai, ".Montzion-novo-")
	if err != nil {
		return fmt.Errorf("sem permissão para atualizar em %s; baixe pelo botão de download e arraste para a pasta Aplicativos", pai)
	}
	defer os.RemoveAll(novo)
	if saida, err := exec.Command("/usr/bin/ditto", "-x", "-k", zip, novo).CombinedOutput(); err != nil {
		return fmt.Errorf("descompactar: %v %s", err, strings.TrimSpace(string(saida)))
	}
	appNovo := filepath.Join(novo, "Montzion.app")
	if v := versaoDoApp(appNovo); v != nova {
		return fmt.Errorf("o pacote baixado é da versão %q, e não %s", v, nova)
	}
	_ = exec.Command("/usr/bin/xattr", "-cr", appNovo).Run()
	if saida, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", appNovo).CombinedOutput(); err != nil {
		return fmt.Errorf("a assinatura da versão nova não confere: %s", strings.TrimSpace(string(saida)))
	}
	antigo := filepath.Join(pai, ".Montzion-antigo-"+strconv.Itoa(os.Getpid())+".app")
	if err := os.Rename(app, antigo); err != nil {
		return fmt.Errorf("não consegui trocar a versão: %v", err)
	}
	if err := os.Rename(appNovo, app); err != nil {
		_ = os.Rename(antigo, app)
		return fmt.Errorf("não consegui trocar a versão: %v", err)
	}
	_ = exec.Command("/bin/chmod", "-R", "u+w", antigo).Run() // cópia vinda de um .dmg pode estar só para leitura
	_ = os.RemoveAll(antigo)                                  // o Montzion em uso continua rodando até fechar
	registrarLog("atualização: versão %s instalada em %s; reabrindo", nova, app)
	// Abre o novo depois que este processo sair (um processo à parte, que espera).
	espera := fmt.Sprintf(`while kill -0 %d 2>/dev/null; do sleep 0.3; done; sleep 0.5; /usr/bin/open %q`, os.Getpid(), app)
	cmd := exec.Command("/bin/sh", "-c", espera)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("versão nova instalada, mas não consegui reabrir: feche e abra o Montzion (%v)", err)
	}
	go func() {
		time.Sleep(1500 * time.Millisecond) // a resposta chega à página ("Reiniciando…") antes de a janela fechar
		if reiniciarAplicativo != nil {
			reiniciarAplicativo()
			time.Sleep(3 * time.Second) // dá tempo de o Mac fechar direito (senão a abertura seguinte acha que caiu)
		}
		_ = os.Remove(marcaNativo()) // atualização não é queda
		os.Exit(0)
	}()
	return nil
}
