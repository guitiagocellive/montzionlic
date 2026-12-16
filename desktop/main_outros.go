//go:build !windows && !darwin

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Fora do Windows o aplicativo não instala nada. Para testar a ponte do robô com um Chromium já aberto
// com --remote-debugging-port: MONTZION_PONTE_PORTA=9222 MONTZION_ENDERECO=... MONTZION_COMPRAS=... ./montzion
//
// Modo do Mac (janela do Chrome em modo aplicativo, app_navegador.go), para testar fora do Mac:
// MONTZION_NAVEGADOR=/caminho/do/chromium [MONTZION_NAVEGADOR_ARGS=--headless=new] MONTZION_ENDERECO=... ./montzion
func main() {
	if nav := os.Getenv("MONTZION_NAVEGADOR"); nav != "" {
		trava, err := net.Listen("tcp", portaTrava)
		if err != nil {
			resposta, _ := perguntarAberto(pedidoFocar, 8e9)
			fmt.Println("já aberto:", resposta, abertoRespondeuBem(resposta))
			return
		}
		cfg := configuracao()
		cfg.Plataforma = valorOu("MONTZION_ENDERECO", cfg.Plataforma)
		cfg.Compras = valorOu("MONTZION_COMPRAS", cfg.Compras)
		cfg.Login, cfg.Portal = os.Getenv("MONTZION_LOGIN"), os.Getenv("MONTZION_PORTAL")
		a := &appNavegador{navegador: nav, perfil: filepath.Join(pastaInstalacao(), "Navegador"), cfg: cfg, sistema: "linux", extras: strings.Fields(os.Getenv("MONTZION_NAVEGADOR_ARGS")),
			// Teste: em vez de abrir o navegador padrão, só registra (o teste confere no registro).
			abrirFora: func(e string) { registrarLog("teste: abriria no navegador padrão: %s", e) }}
		if err := rodarAppNavegador(a, trava); err != nil {
			fmt.Println("erro:", err)
			os.Exit(1)
		}
		return
	}
	porta, _ := strconv.Atoi(os.Getenv("MONTZION_PONTE_PORTA"))
	if porta == 0 {
		fmt.Println("O aplicativo Montzion é para Windows. Use https://montzion.com.br no navegador.")
		return
	}
	cfg := configPonte{Plataforma: valorOu("MONTZION_ENDERECO", "https://montzion.com.br"), Compras: valorOu("MONTZION_COMPRAS", "https://cnetmobile.estaleiro.serpro.gov.br"), Login: os.Getenv("MONTZION_LOGIN"), Portal: os.Getenv("MONTZION_PORTAL")}
	ws, err := enderecoDevTools(porta, 15e9)
	if err != nil {
		fmt.Println("erro:", err)
		os.Exit(1)
	}
	cdp, err := conectarCDP(ws)
	if err != nil {
		fmt.Println("erro:", err)
		os.Exit(1)
	}
	fmt.Println("ponte ligada")
	if err := novaPonte(cfg, cdp).Rodar(); err != nil {
		fmt.Println("erro:", err)
		os.Exit(1)
	}
}

func valorOu(nome, padrao string) string {
	if v := os.Getenv(nome); v != "" {
		return v
	}
	return padrao
}
