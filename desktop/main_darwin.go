//go:build darwin

// Montzion para Mac: o Montzion.app abre a plataforma numa janela do Chrome (ou Edge) em modo aplicativo, com perfil
// só do Montzion, e liga o robô de lances por ela (veja app_navegador.go).
//
// Instalação como a de qualquer aplicativo do Mac: arrastar o Montzion para a pasta Aplicativos. Aberto de fora dela
// (ex.: direto da pasta Transferências), ele explica isso e abre mesmo assim se a pessoa quiser. Ele não se copia
// sozinho: as cópias feitas pelo próprio aplicativo (3.1.49–3.1.50) deixavam dois Montzion no Mac e falhavam ao abrir
// a cópia nova; as sobras dessas versões são apagadas aqui.
//
// O Montzion.app só dispara e sai: quem fica rodando é uma cópia dele em segundo plano ("--fundo"). Assim, clicar de
// novo no ícone abre o Montzion.app outra vez, e ele traz a janela aberta para a frente (um aplicativo do Mac que
// ficasse aberto sem janela própria não receberia esse clique). Se o Montzion aberto não mostrar a janela (ficou
// preso, versão antiga), a nova abertura o encerra e começa do zero; nada fica rodando sem janela.
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--fundo" {
		rodarFundo(caminhoDoLink(args[1:]))
		return
	}
	if len(args) > 0 && args[0] == "--preparar-navegador" {
		if prepararNavegadorProprio() == nil {
			avisoMac("Pronto: da próxima vez que abrir, o Montzion aparece no Dock com o próprio ícone.")
		}
		return
	}
	// A abertura nunca fica presa (caixa de mensagem esquecida, Mac lento): no máximo 3 minutos — a não ser que este
	// processo seja o próprio Montzion aberto (janela do Mac), que segue até a pessoa fechar.
	go func() {
		time.Sleep(3 * time.Minute)
		if nativoAberto.Load() {
			return
		}
		registrarLog("abertura demorou demais; saindo")
		os.Exit(0)
	}()
	defer func() {
		if r := recover(); r != nil {
			registrarLog("erro inesperado: %v", r)
			dialogo(fmt.Sprintf("Erro inesperado no Montzion: %v\n\nA plataforma vai abrir no navegador, com o diagnóstico para mandar ao suporte.", r), "", "OK")
			falhaAoAbrir(fmt.Sprintf("erro inesperado: %v", r), "")
		}
	}()
	caminho := caminhoDoLink(args)
	registrarLog("abrindo o Montzion %s (macOS %s, %s) de %s", versao, saidaComando("/usr/bin/sw_vers", "-productVersion"), runtime.GOARCH, valorOuTraco(pacoteApp()))
	if bundle := pacoteApp(); bundle != "" {
		apagarSobrasDeInstalacao(bundle)
		if !continuarForaDeAplicativos(bundle) {
			return
		}
	}
	// Já aberto: traz a janela para a frente. Se ele não mostrar a janela (preso) ou for outra versão, é fechado.
	pedido := pedidoFocar
	if caminho != "" {
		pedido = pedidoAbrir(caminho)
	}
	if resposta, ok := perguntarAberto(pedido, 8*time.Second); ok && abertoRespondeuBem(resposta) {
		return
	} else if ok || travaOcupada() {
		registrarLog("o Montzion aberto não mostrou a janela (resposta %q); fechando para abrir de novo", resposta)
	}
	encerrarAberto()
	// Janela própria do Mac (WebKit do sistema, sem Chrome). Só se não der (macOS antigo) segue pelo modo navegador.
	if trava, err := net.Listen("tcp", portaTrava); err == nil {
		nativoAberto.Store(true)
		errNativo := rodarNativo(caminho, trava)
		nativoAberto.Store(false)
		trava.Close()
		if errNativo == nil {
			return
		}
		registrarLog("janela própria do Mac indisponível (%v); usando o modo navegador", errNativo)
		if strings.Contains(errNativo.Error(), "fechou sozinha") {
			// A janela nova está caindo neste Mac: mostra o diagnóstico (para o suporte corrigir) e segue pelo modo antigo.
			falhaAoAbrir(errNativo.Error(), caminho)
		}
	}
	eu, err := os.Executable()
	if err != nil {
		registrarLog("não achou o próprio arquivo: %v", err)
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
		registrarLog("outro Montzion já está aberto; este sai")
		return
	}
	defer trava.Close()
	arquivoPid := filepath.Join(pastaInstalacao(), "montzion.pid")
	_ = os.MkdirAll(pastaInstalacao(), 0o755)
	_ = os.WriteFile(arquivoPid, []byte(strconv.Itoa(os.Getpid())), 0o644)
	defer os.Remove(arquivoPid)
	// Navegador: o próprio do Montzion (nome e ícone do Montzion no Dock); sem ele ainda, o Chrome/Edge instalado,
	// enquanto o próprio é baixado por trás (só na primeira vez). Perfis separados: o do navegador próprio não
	// pode abrir um perfil criado por um Chrome mais novo.
	navegador := navegadorProprio()
	perfil := filepath.Join(pastaInstalacao(), "PerfilMontzion")
	if navegador != "" && precisaPrepararNavegador() {
		prepararNavegadorPorTras() // versão nova do navegador: baixa por trás; a anterior segue valendo até lá
	}
	if navegador == "" {
		perfil = filepath.Join(pastaInstalacao(), "Navegador")
		instalado := procurarNavegadorMac()
		if precisaPrepararNavegador() {
			if instalado != "" {
				prepararNavegadorPorTras()
				avisoMac("Preparando o navegador próprio do Montzion (só desta vez). Enquanto isso, ele abre pelo Chrome.")
			} else {
				avisoMac("Preparando o Montzion pela primeira vez (baixando o navegador, cerca de 200 MB). Ele abre sozinho quando terminar.")
				if prepararNavegadorProprio() == nil {
					navegador = navegadorProprio()
					perfil = filepath.Join(pastaInstalacao(), "PerfilMontzion")
				}
			}
		}
		if navegador == "" {
			navegador = instalado
		}
	}
	if navegador == "" {
		registrarLog("Chrome/Edge não encontrados")
		if dialogo("O Montzion no Mac abre pelo Google Chrome (ou Microsoft Edge), que não foi encontrado neste Mac.\n\nInstale o Chrome e abra o Montzion de novo. Enquanto isso, a plataforma abre no seu navegador (sem o robô de lances).", "", "Agora não", "Baixar o Chrome") == "Baixar o Chrome" {
			abrirNoNavegador("https://www.google.com/chrome/")
		}
		falhaAoAbrir("Chrome/Edge não encontrados e o navegador do Montzion não está pronto", caminho)
		return
	}
	cfg := configuracao()
	if caminho != "" {
		cfg.Plataforma = endereco + caminho
	}
	registrarLog("navegador: %s", navegador)
	a := &appNavegador{navegador: navegador, perfil: perfil, cfg: cfg, sistema: "mac", abrirFora: abrirNoNavegador,
		errosNavegador: filepath.Join(pastaInstalacao(), "navegador-erros.log")}
	proprio := strings.HasPrefix(navegador, pastaNavegadorProprio())
	if proprio {
		// Navegador próprio (Chrome for Testing): sem a faixa "Chrome for Testing é destinado apenas a testes
		// automatizados…" no alto da janela (que fazia o Montzion parecer uma aba do Google). Só esta opção a tira;
		// ela não muda nada nas páginas (não é o modo de automação: navigator.webdriver continua falso).
		a.extras = append(a.extras, "--test-type=gpu")
		encerrarNavegadorSolto(navegador, perfil)
		ajustarNavegadorPronto(filepath.Dir(filepath.Dir(filepath.Dir(navegador))))
		apagarAtalhosDoNavegador()
	}
	reiniciarAplicativo = func() { a.atual().fechar() }
	err = rodarAppNavegador(a, trava)
	if err != nil && proprio {
		// O navegador próprio não abriu: em vez de cair numa aba do navegador padrão (sem o robô), abre pelo Chrome
		// instalado, em janela própria e com o robô, como antes do navegador próprio. O próprio é refeito depois.
		registrarLog("navegador próprio não abriu (%v); erros dele: %s", err, valorOuTraco(a.ultimosErrosNavegador()))
		marcarNavegadorProprioFalhou(navegador, err)
		if instalado := procurarNavegadorMac(); instalado != "" {
			registrarLog("abrindo pelo navegador instalado: %s", instalado)
			b := &appNavegador{navegador: instalado, perfil: filepath.Join(pastaInstalacao(), "Navegador"), cfg: cfg, sistema: "mac", abrirFora: abrirNoNavegador,
				errosNavegador: filepath.Join(pastaInstalacao(), "navegador-erros.log")}
			a.mu.Lock()
			a.substituto = b
			a.mu.Unlock()
			err = rodarAppNavegador(b, nil)
		}
	}
	if err != nil {
		registrarLog("%v", err)
		dialogo("O Montzion não conseguiu abrir a janela dele: "+err.Error()+"\n\nA plataforma vai abrir no navegador (sem o robô) com o botão \"Copiar diagnóstico\". O diagnóstico também já foi copiado: é só colar na conversa com o suporte.", "", "OK")
		falhaAoAbrir(err.Error(), caminho)
	}
}

// nativoAberto: este processo é o Montzion aberto com a janela do Mac.
var nativoAberto atomic.Bool

func travaOcupada() bool {
	l, err := net.Listen("tcp", portaTrava)
	if err != nil {
		return true
	}
	l.Close()
	return false
}

// encerrarAberto fecha o Montzion que estiver rodando (pedido "fechar"; se não sair, encerra o processo) e as aberturas
// antigas que ficaram presas (ex.: esperando uma caixa de mensagem que não apareceu). Só processos "montzion" deste
// usuário; o próprio processo fica.
func encerrarAberto() {
	if travaOcupada() {
		if mandarPedido(pedidoFechar, 12*time.Second) {
			esperarTravaLivre(5 * time.Second)
		}
	}
	if travaOcupada() {
		if dados, err := os.ReadFile(filepath.Join(pastaInstalacao(), "montzion.pid")); err == nil {
			if pid, _ := strconv.Atoi(strings.TrimSpace(string(dados))); pid > 1 && pid != os.Getpid() && ehMontzion(pid) {
				registrarLog("o Montzion aberto (processo %d) não fechou; encerrando à força", pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
				esperarTravaLivre(3 * time.Second)
			}
		}
	}
	saida, _ := exec.Command("pgrep", "-x", "-U", strconv.Itoa(os.Getuid()), "montzion").Output()
	for _, campo := range strings.Fields(string(saida)) {
		pid, _ := strconv.Atoi(campo)
		if pid <= 1 || pid == os.Getpid() || pid == os.Getppid() {
			continue
		}
		// O download do navegador próprio (processo separado) não é uma abertura presa: segue.
		if args, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output(); err == nil && strings.Contains(string(args), "--preparar-navegador") {
			continue
		}
		registrarLog("encerrando abertura antiga do Montzion que ficou presa (processo %d)", pid)
		_ = syscall.Kill(pid, syscall.SIGTERM)
		go func(pid int) {
			time.Sleep(2 * time.Second)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}(pid)
	}
	if len(strings.Fields(string(saida))) > 1 {
		time.Sleep(2500 * time.Millisecond)
	}
}

// ehMontzion: o processo é deste programa (o número do processo no arquivo pode ter sido reaproveitado por outro).
func ehMontzion(pid int) bool {
	saida, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	return err == nil && strings.HasSuffix(strings.TrimSpace(string(saida)), "montzion")
}

// prepararNavegadorPorTras baixa o navegador próprio num processo separado (continua mesmo se o Montzion fechar).
func prepararNavegadorPorTras() {
	eu, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(eu, "--preparar-navegador")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		registrarLog("navegador próprio: não começou a preparar: %v", err)
		return
	}
	_ = cmd.Process.Release()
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

// pastasAplicativos: /Applications e ~/Applications.
func pastasAplicativos() []string {
	home, _ := os.UserHomeDir()
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

// continuarForaDeAplicativos: aberto de fora da pasta Aplicativos (ex.: direto da pasta Transferências), explica como
// instalar. Devolve true para abrir (já está em Aplicativos, ou a pessoa quis abrir assim mesmo).
func continuarForaDeAplicativos(bundle string) bool {
	for _, p := range pastasAplicativos() {
		if filepath.Dir(bundle) == p {
			return true
		}
	}
	instalado := ""
	for _, p := range pastasAplicativos() {
		if _, err := os.Stat(filepath.Join(p, nomeApp+".app")); err == nil {
			instalado = filepath.Join(p, nomeApp+".app")
			break
		}
	}
	if instalado != "" && versaoDoApp(instalado) == versao {
		return true // a mesma versão já está instalada: abre sem perguntar
	}
	texto := "Para instalar, arraste o Montzion para a pasta Aplicativos (no Finder, da pasta Transferências para Aplicativos) e abra de lá.\n\nAssim ele fica num lugar só e aparece no Launchpad."
	if instalado != "" {
		texto = fmt.Sprintf("Esta é a versão %s e a da pasta Aplicativos é a %s.\n\nPara atualizar, arraste este Montzion para a pasta Aplicativos e escolha \"Substituir\". Depois abra de lá.", versao, valorOuTraco(versaoDoApp(instalado)))
	}
	if dialogo(texto, bundle, "Abrir assim mesmo", "Mostrar no Finder") != "Mostrar no Finder" {
		return true
	}
	home, _ := os.UserHomeDir()
	baixado := filepath.Join(home, "Downloads", nomeApp+".app")
	if _, err := os.Stat(baixado); err == nil {
		_ = exec.Command("/usr/bin/open", "-R", baixado).Run() // a pasta Transferências, com o Montzion selecionado
	} else {
		_ = exec.Command("/usr/bin/open", filepath.Join(home, "Downloads")).Run()
	}
	_ = exec.Command("/usr/bin/open", "/Applications").Run()
	return false
}

func valorOuTraco(s string) string {
	if s == "" {
		return "anterior"
	}
	return s
}

// apagarSobrasDeInstalacao: as versões 3.1.49–3.1.50 se copiavam para a pasta Aplicativos e, se não desse, para a
// pasta Aplicativos do usuário (~/Applications), deixando dois Montzion; uma cópia interrompida deixava
// "Montzion.app.novo". Rodando da pasta Aplicativos, apaga essas sobras.
func apagarSobrasDeInstalacao(bundle string) {
	pastas := pastasAplicativos()
	for _, p := range pastas {
		if sobra := filepath.Join(p, nomeApp+".app.novo"); existe(sobra) {
			registrarLog("apagando sobra de instalação: %s", sobra)
			_ = os.RemoveAll(sobra)
		}
	}
	principal := filepath.Join(pastas[0], nomeApp+".app")
	if bundle == principal {
		if duplicado := filepath.Join(pastas[1], nomeApp+".app"); existe(duplicado) {
			registrarLog("apagando cópia duplicada do Montzion: %s", duplicado)
			_ = os.RemoveAll(duplicado)
		}
	}
}

func existe(caminho string) bool {
	_, err := os.Stat(caminho)
	return err == nil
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
	// "giving up after": a caixa some sozinha em 2 minutos (o Montzion nunca fica preso esperando uma caixa escondida).
	script := fmt.Sprintf(`display dialog %s with title %s buttons {%s} default button %s giving up after 120`, aspas(texto), aspas(nomeApp), strings.Join(lista, ", "), aspas(botoes[len(botoes)-1]))
	if icone != "" {
		if _, err := os.Stat(filepath.Join(icone, "Contents", "Resources", "montzion.icns")); err == nil {
			script += " with icon POSIX file " + aspas(filepath.Join(icone, "Contents", "Resources", "montzion.icns"))
		}
	} else {
		script += " with icon note"
	}
	// "activate" traz a caixa para a frente (o Montzion não tem janela própria para ela aparecer em cima).
	saida, err := exec.Command("/usr/bin/osascript", "-e", "activate", "-e", script).Output()
	if err != nil {
		return "" // fechou a caixa (Esc) ou o AppleScript não rodou
	}
	// Resposta: "button returned:Abrir, gave up:false" (com "gave up:true" e botão vazio quando a caixa sumiu sozinha).
	_, botao, _ := strings.Cut(strings.TrimSpace(string(saida)), "button returned:")
	botao, _, _ = strings.Cut(botao, ", gave up:")
	return strings.TrimSpace(botao)
}
