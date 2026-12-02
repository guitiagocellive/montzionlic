//go:build darwin

// Montzion para Mac: o Montzion.app abre a plataforma numa janela do Chrome (ou Edge) em modo aplicativo, com perfil
// só do Montzion, e liga o robô de lances por ela (veja app_navegador.go).
//
// Aberto de fora da pasta Aplicativos (ex.: direto da pasta Transferências), oferece se copiar para lá; aberto de
// novo com uma versão já instalada, fecha a versão aberta e entra no lugar dela (atualização).
//
// O Montzion.app só dispara e sai: quem fica rodando é uma cópia dele em segundo plano ("--fundo"). Assim, clicar de
// novo no ícone abre o Montzion.app outra vez, e ele traz a janela aberta para a frente (um aplicativo do Mac que
// ficasse aberto sem janela própria não receberia esse clique).
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--fundo" {
		rodarFundo(caminhoDoLink(args[1:]))
		return
	}
	defer func() {
		if r := recover(); r != nil {
			registrarLog("erro inesperado: %v", r)
			dialogo(fmt.Sprintf("Erro inesperado no Montzion: %v\n\nA plataforma vai abrir no navegador.", r), "", "OK")
			abrirNoNavegador(endereco)
		}
	}()
	caminho := caminhoDoLink(args)
	eu, err := os.Executable()
	if err != nil {
		registrarLog("não achou o próprio arquivo: %v", err)
	}
	if bundle := pacoteApp(); bundle != "" {
		if novo := instalarNoMac(bundle); novo != "" {
			// A cópia instalada abre no lugar desta.
			saida, err := exec.Command("/usr/bin/open", "-n", novo).CombinedOutput()
			if err == nil {
				return
			}
			registrarLog("não abriu %s pelo Finder: %v %s", novo, err, strings.TrimSpace(string(saida)))
			// Segue com o programa da cópia instalada (o desta pasta temporária do Mac pode já não existir).
			eu = filepath.Join(novo, "Contents", "MacOS", "montzion")
		}
	}
	if l, err := net.Listen("tcp", portaTrava); err != nil {
		// Já aberto: traz para a frente (ou abre a página do link).
		pedido := pedidoFocar
		if caminho != "" {
			pedido = pedidoAbrir(caminho)
		}
		if mandarPedido(pedido, 3*time.Second) {
			return
		}
		registrarLog("outro Montzion segura a trava, mas não respondeu")
		return
	} else {
		l.Close()
	}
	if eu == "" {
		rodarFundo(caminho)
		return
	}
	cmd := exec.Command(eu, "--fundo")
	if caminho != "" {
		cmd.Args = append(cmd.Args, protocoloLink+"://abrir?caminho="+caminho)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		registrarLog("não abriu em segundo plano: %v", err)
		rodarFundo(caminho) // aqui mesmo
		return
	}
	_ = cmd.Process.Release()
}

// rodarFundo: o Montzion aberto (segue até a janela da plataforma ser fechada).
func rodarFundo(caminho string) {
	trava, err := net.Listen("tcp", portaTrava)
	if err != nil {
		mandarPedido(pedidoFocar, 3*time.Second)
		return
	}
	defer trava.Close()
	navegador := procurarNavegadorMac()
	if navegador == "" {
		registrarLog("Chrome/Edge não encontrados")
		if dialogo("O Montzion no Mac abre pelo Google Chrome (ou Microsoft Edge), que não foi encontrado neste Mac.\n\nInstale o Chrome e abra o Montzion de novo. Enquanto isso, a plataforma abre no seu navegador (sem o robô de lances).", "", "Agora não", "Baixar o Chrome") == "Baixar o Chrome" {
			abrirNoNavegador("https://www.google.com/chrome/")
		}
		abrirNoNavegador(endereco + caminho)
		return
	}
	cfg := configuracao()
	if caminho != "" {
		cfg.Plataforma = endereco + caminho
	}
	a := &appNavegador{navegador: navegador, perfil: filepath.Join(pastaInstalacao(), "Navegador"), cfg: cfg, sistema: "mac"}
	if err := rodarAppNavegador(a, trava); err != nil {
		registrarLog("%v", err)
		dialogo("Não foi possível abrir o Montzion: "+err.Error()+"\n\nA plataforma vai abrir no navegador.", "", "OK")
		abrirNoNavegador(endereco + caminho)
	}
}

func procurarNavegadorMac() string {
	home, _ := os.UserHomeDir()
	var caminhos []string
	for _, base := range []string{"/Applications", filepath.Join(home, "Applications")} {
		for _, app := range []string{
			"Google Chrome.app/Contents/MacOS/Google Chrome",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"Brave Browser.app/Contents/MacOS/Brave Browser",
			"Chromium.app/Contents/MacOS/Chromium",
		} {
			caminhos = append(caminhos, filepath.Join(base, app))
		}
	}
	for _, c := range caminhos {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func abrirNoNavegador(endereco string) {
	_ = exec.Command("/usr/bin/open", endereco).Start()
}

// pacoteApp: a pasta Montzion.app de onde este programa está rodando ("" fora de um .app, como nos testes).
func pacoteApp() string {
	eu, err := os.Executable()
	if err != nil {
		return ""
	}
	eu, _ = filepath.EvalSymlinks(eu)
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(eu))) // .../Montzion.app/Contents/MacOS/montzion
	if !strings.HasSuffix(bundle, ".app") || filepath.Base(filepath.Dir(eu)) != "MacOS" {
		return ""
	}
	return bundle
}

// instalarNoMac copia o Montzion.app para a pasta Aplicativos quando ele foi aberto de outro lugar. Devolve o
// caminho da cópia instalada ("" = seguir com este mesmo, já instalado ou se a pessoa não quis copiar).
func instalarNoMac(bundle string) string {
	home, _ := os.UserHomeDir()
	pastas := []string{"/Applications", filepath.Join(home, "Applications")}
	for _, p := range pastas {
		if filepath.Dir(bundle) == p {
			return "" // já está em Aplicativos
		}
	}
	destino := ""
	for _, p := range pastas {
		if _, err := os.Stat(filepath.Join(p, nomeApp+".app")); err == nil {
			destino = filepath.Join(p, nomeApp+".app")
			break
		}
	}
	atualizacao := destino != ""
	if atualizacao && versaoDoApp(destino) == versao {
		return destino // a mesma versão já está em Aplicativos: abre a de lá, sem copiar de novo
	}
	if !atualizacao {
		if dialogo("Instalar o Montzion na pasta Aplicativos deste Mac?\n\nDepois é só abrir pelo Launchpad ou pela pasta Aplicativos (dica: arraste o ícone para o Dock).", bundle, "Agora não", "Instalar") != "Instalar" {
			return ""
		}
		destino = filepath.Join(pastas[0], nomeApp+".app")
	} else if mandarPedido(pedidoFechar, 15*time.Second) {
		registrarLog("atualização: o Montzion aberto foi fechado para abrir a versão nova")
		esperarTravaLivre(10 * time.Second)
	}
	err := copiarApp(bundle, destino)
	if err != nil && !atualizacao {
		registrarLog("não copiou para %s: %v; tentando na pasta Aplicativos do usuário", destino, err)
		_ = os.MkdirAll(pastas[1], 0o755)
		destino = filepath.Join(pastas[1], nomeApp+".app")
		err = copiarApp(bundle, destino)
	}
	if err != nil {
		registrarLog("instalação falhou: %v", err)
		dialogo("Não foi possível copiar o Montzion para a pasta Aplicativos: "+err.Error()+"\n\nEle vai abrir mesmo assim. Você também pode arrastar o Montzion para a pasta Aplicativos pelo Finder.", bundle, "OK")
		return ""
	}
	registrarLog("instalado em %s", destino)
	if !atualizacao {
		dialogo("Montzion instalado na pasta Aplicativos!\n\nAgora ele vai abrir. O arquivo baixado pode ir para o Lixo.", destino, "OK")
	}
	return destino
}

// copiarApp copia o .app inteiro (com o ditto do próprio Mac, que mantém assinatura e atributos) e troca o antigo.
func copiarApp(origem, destino string) error {
	novo := destino + ".novo"
	_ = os.RemoveAll(novo)
	if saida, err := exec.Command("/usr/bin/ditto", origem, novo).CombinedOutput(); err != nil {
		_ = os.RemoveAll(novo)
		return fmt.Errorf("%v %s", err, strings.TrimSpace(string(saida)))
	}
	if err := os.RemoveAll(destino); err != nil {
		_ = os.RemoveAll(novo)
		return err
	}
	return os.Rename(novo, destino)
}

// versaoDoApp: a versão escrita no Info.plist de um Montzion.app ("" se não der para ler).
func versaoDoApp(app string) string {
	dados, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`).FindSubmatch(dados)
	if m == nil {
		return ""
	}
	return string(m[1])
}

func esperarTravaLivre(espera time.Duration) {
	limite := time.Now().Add(espera)
	for time.Now().Before(limite) {
		if l, err := net.Listen("tcp", portaTrava); err == nil {
			l.Close()
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// dialogo mostra uma caixa de mensagem do Mac (pelo AppleScript do próprio sistema) e devolve o botão clicado. O
// último botão é o principal. icone: o .app cujo ícone aparece na caixa ("" = ícone de aviso).
func dialogo(texto, icone string, botoes ...string) string {
	aspas := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	lista := make([]string, len(botoes))
	for i, b := range botoes {
		lista[i] = aspas(b)
	}
	script := fmt.Sprintf(`display dialog %s with title %s buttons {%s} default button %s`, aspas(texto), aspas(nomeApp), strings.Join(lista, ", "), aspas(botoes[len(botoes)-1]))
	if icone != "" {
		if _, err := os.Stat(filepath.Join(icone, "Contents", "Resources", "montzion.icns")); err == nil {
			script += " with icon POSIX file " + aspas(filepath.Join(icone, "Contents", "Resources", "montzion.icns"))
		}
	} else {
		script += " with icon note"
	}
	saida, err := exec.Command("/usr/bin/osascript", "-e", script).Output()
	if err != nil {
		return "" // fechou a caixa (Esc) ou o AppleScript não rodou
	}
	_, botao, _ := strings.Cut(strings.TrimSpace(string(saida)), "button returned:")
	return strings.TrimSpace(botao)
}
