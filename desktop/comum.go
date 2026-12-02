package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
)

const (
	endereco = "https://montzion.com.br"
	nomeApp  = "Montzion"
	versao   = "3.1.49"
)

// Pasta do Montzion no computador: %LOCALAPPDATA%\Montzion no Windows e ~/Library/Application Support/Montzion no Mac.
func pastaInstalacao() string {
	if runtime.GOOS == "darwin" {
		if base, err := os.UserConfigDir(); err == nil {
			return filepath.Join(base, nomeApp)
		}
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, nomeApp)
}

// Registro do que aconteceu (para descobrir erros em computadores de clientes):
// %LOCALAPPDATA%\Montzion\montzion.log
func registrarLog(formato string, args ...any) {
	pasta := pastaInstalacao()
	_ = os.MkdirAll(pasta, 0o755)
	f, err := os.OpenFile(filepath.Join(pasta, "montzion.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s v%s  %s\r\n", time.Now().Format("2006-01-02 15:04:05.000"), versao, fmt.Sprintf(formato, args...))
}

// Trava: só um Montzion aberto por vez (e só uma ponte do robô).
const portaTrava = "127.0.0.1:47811"

func portaLivre() int {
	for p := 9333; p < 9400; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			l.Close()
			return p
		}
	}
	return 9333
}

// Janela do gov.br/Compras: pedidos de recarregar vindos da ponte (lidos por abrirCompras no Windows).
var (
	recarregarComprasForcado   atomic.Bool // "Recarregar a janela do gov.br" (botão da plataforma)
	recarregarComprasSeFechada atomic.Bool // "Entrar com gov.br" sem login: se a janela estava fechada/parada, recarrega
)

func marcarRecarregarCompras(forcar bool) {
	if forcar {
		recarregarComprasForcado.Store(true)
	} else {
		recarregarComprasSeFechada.Store(true)
	}
}

func configuracao() configPonte {
	return configPonte{
		Plataforma: endereco,
		Compras:    "https://cnetmobile.estaleiro.serpro.gov.br",
		// Login de fornecedor direto no gov.br (o mesmo do botão "Entrar com Gov.br" do Compras.gov.br).
		Login:  "https://sso.acesso.gov.br/authorize?response_type=code&client_id=comprasnet.gov.br&scope=openid+profile+email+phone+govbr_confiabilidades&state=F&redirect_uri=https://www.comprasnet.gov.br/seguro/landing_sso.asp",
		Portal: "https://www.comprasnet.gov.br",
	}
}
