package main

// Montzion numa janela do Chrome/Edge em modo aplicativo (sem barra de endereço), com um perfil só do Montzion.
// É como o aplicativo roda no Mac (no Windows ele tem janela própria). O navegador abre com a porta de controle
// (--remote-debugging-port, só neste computador) e a ponte do robô se liga por ela, como na janela do Windows:
// a plataforma ganha a função do robô, a janela do Compras.gov.br abre como outra janela do mesmo navegador e,
// depois do login, vai para o Dock (minimizada) enquanto o robô trabalha com ela.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Script que diz à plataforma que ela está dentro do aplicativo (versão e sistema, para o aviso de atualização).
func scriptAplicativo(sistema string) string {
	return fmt.Sprintf(`window.montzionApp = Object.freeze({ versao: %q, janelaPropria: true, sistema: %q });`, versao, sistema)
}

// Página mostrada enquanto o navegador liga (a plataforma entra logo depois, já com a função do robô).
const paginaAbrindo = `data:text/html;charset=utf-8,<!doctype html><title>Montzion</title><body style="margin:0;display:flex;height:100vh;align-items:center;justify-content:center;font:15px -apple-system,system-ui,sans-serif;color:%236b7280;background:%23f7f8fa">Abrindo o Montzion…</body>`

// scriptPopupsCompras: nas janelas do gov.br/Compras.gov.br (modo navegador), pop-ups e formulários que abririam
// outra janela abrem na própria janela, como a janela do Compras faz no Windows. O portal abre a sala de disputa
// assim ("Você está sendo redirecionado ao módulo de Dispensas…") e o Chrome bloqueia pop-up aberto por script.
// Avisos do portal (/popup/popup.asp) são descartados. Só endereços do gov.br (ou do próprio site da página).
const scriptPopupsCompras = `(() => {
  if (window.__montzionPopups) return;
  window.__montzionPopups = true;
  const ehAviso = (u) => /\/popup\/|popup\.asp/i.test(u);
  const mesmoLugar = (u) => {
    try { const x = new URL(u, location.href); return /^https?:$/.test(x.protocol) && (/\.gov\.br$/i.test(x.hostname) || x.host === location.host); } catch (e) { return false; }
  };
  const original = window.open;
  window.open = function (u, nome, specs) {
    let alvo = "";
    try { alvo = new URL(String(u || ""), location.href).href; } catch (e) {}
    if (!u || ehAviso(alvo) || /^about:/i.test(alvo)) return null;
    if (mesmoLugar(alvo)) { window.top.location.href = alvo; return null; }
    return original.apply(this, arguments);
  };
  // Formulário com target de janela nova (_blank ou nome que não é de um quadro desta página): vai para a janela toda.
  const ajustar = (f) => {
    try {
      const t = (f.getAttribute("target") || "").trim();
      if (!t || /^_(self|parent|top)$/i.test(t)) return;
      let quadro = false;
      try { quadro = !!window.top.frames[t]; } catch (e) {}
      if (!quadro && mesmoLugar(f.action || location.href)) f.target = "_top";
    } catch (e) {}
  };
  document.addEventListener("submit", (e) => ajustar(e.target), true);
  const enviar = HTMLFormElement.prototype.submit;
  HTMLFormElement.prototype.submit = function () { ajustar(this); return enviar.apply(this, arguments); };
  document.addEventListener("click", (e) => {
    const a = e.target && e.target.closest ? e.target.closest("a[target]") : null;
    if (!a) return;
    const t = (a.getAttribute("target") || "").trim();
    let quadro = false;
    try { quadro = !!window.top.frames[t]; } catch (e2) {}
    if (/^_blank$/i.test(t) || (!quadro && !/^_(self|parent|top)$/i.test(t))) {
      if (ehAviso(a.href)) { e.preventDefault(); return; }
      if (mesmoLugar(a.href)) a.target = "_top";
    }
  }, true);
})();`

// argumentosNavegador: o navegador com perfil próprio, porta de controle e sem frear as janelas que ficam atrás
// ou minimizadas (a janela do Compras.gov.br trabalha minimizada durante a disputa).
func argumentosNavegador(porta int, perfil string) []string {
	return []string{
		fmt.Sprintf("--remote-debugging-port=%d", porta),
		"--user-data-dir=" + perfil,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-quic",
		"--disable-background-timer-throttling",
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--window-size=1360,880",
		"--app=" + paginaAbrindo,
	}
}

type appNavegador struct {
	navegador string
	perfil    string
	cfg       configPonte
	sistema   string   // "mac"
	extras    []string // argumentos a mais para o navegador (testes)
	// abrirFora: abre um link no navegador padrão da pessoa (Mac: "open"). nil = links abrem como o Chrome quiser.
	abrirFora func(endereco string)
	cmd       *exec.Cmd
	mu        sync.Mutex
	cdp       *clienteCDP
	saiu      chan struct{} // o navegador fechou
	// substituto: abertura que entrou no lugar desta (o navegador próprio do Mac falhou e o Montzion abriu pelo Chrome
	// instalado); os pedidos de uma segunda abertura (trazer para a frente, fechar) vão para ela.
	substituto *appNavegador
	// errosNavegador: o que o navegador escreveu na saída de erros (as últimas linhas vão para o registro se falhar).
	errosNavegador string
}

func (a *appNavegador) atual() *appNavegador {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.substituto != nil {
		return a.substituto.atual()
	}
	return a
}

// ultimosErrosNavegador: as últimas linhas que o navegador escreveu na saída de erros (para o registro).
func (a *appNavegador) ultimosErrosNavegador() string {
	if a.errosNavegador == "" {
		return ""
	}
	dados, err := os.ReadFile(a.errosNavegador)
	if err != nil {
		return ""
	}
	linhas := strings.Split(strings.TrimSpace(string(dados)), "\n")
	if len(linhas) > 6 {
		linhas = linhas[len(linhas)-6:]
	}
	return mascararNumeros(strings.Join(linhas, " | "))
}

// rodarAppNavegador abre o navegador, leva a primeira janela até a plataforma e mantém a ponte do robô ligada até o
// navegador fechar (ou a janela da plataforma ser fechada). trava: a porta que impede dois Montzion abertos; por ela
// chegam os pedidos de uma segunda abertura (trazer para a frente, abrir uma página, fechar para atualizar).
func rodarAppNavegador(a *appNavegador, trava net.Listener) error {
	_ = os.MkdirAll(a.perfil, 0o755)
	// Um Chrome do perfil do Montzion que ficou aberto sem o Montzion (ex.: o Montzion foi encerrado à força) prende o
	// perfil: o Chrome novo entregaria a janela a ele e fecharia na hora, sem o robô. Como a trava garante que não há
	// outro Montzion aberto, qualquer Chrome deste perfil é sobra e é fechado antes.
	encerrarNavegadorDoPerfil(a.perfil)
	arquivoPorta := filepath.Join(a.perfil, "DevToolsActivePort")
	_ = os.Remove(arquivoPorta)
	porta := portaLivre()
	a.cmd = exec.Command(a.navegador, append(argumentosNavegador(porta, a.perfil), a.extras...)...)
	grupoProprio(a.cmd)
	if a.errosNavegador != "" {
		if f, err := os.Create(a.errosNavegador); err == nil {
			a.cmd.Stderr = f
			defer f.Close()
		}
	}
	if err := a.cmd.Start(); err != nil {
		return fmt.Errorf("não abriu %s: %w", a.navegador, err)
	}
	registrarLog("navegador aberto: %s (porta %d)", a.navegador, porta)
	a.saiu = make(chan struct{})
	go func() {
		err := a.cmd.Wait()
		registrarLog("navegador fechou (%v)", err)
		close(a.saiu)
	}()
	if trava != nil {
		go a.atender(trava)
	}
	sinais := make(chan os.Signal, 1)
	signal.Notify(sinais, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sinais)
	go func() {
		if s, ok := <-sinais; ok {
			registrarLog("encerrado pelo sistema (%v); fechando o navegador do Montzion", s)
			a.fechar()
			os.Exit(0)
		}
	}()
	primeira, conectou := true, false
	for {
		ws, real, err := esperarNavegador(arquivoPorta, porta, 60*time.Second, a.saiu)
		if err != nil {
			registrarLog("robô de lances: %v", err)
			if !conectou {
				// Sem janela e sem robô: não fica rodando à toa (o Montzion pareceria aberto sem abrir nada).
				select {
				case <-a.saiu:
					return errors.New("o navegador fechou logo depois de abrir")
				default:
				}
				matarGrupo(a.cmd)
				<-a.saiu
				return errors.New("o navegador abriu, mas não respondeu ao Montzion em 60 s")
			}
		} else if cdp, err := conectarCDP(ws); err != nil {
			registrarLog("robô de lances: não conectou: %v", err)
		} else {
			registrarLog("ponte do robô ligada (porta %d)", real)
			conectou = true
			a.mu.Lock()
			a.cdp = cdp
			a.mu.Unlock()
			if primeira {
				primeira = false
				if err := a.abrirPlataforma(cdp); err != nil {
					registrarLog("não levou a janela até a plataforma: %v", err)
				}
			}
			p := novaPonte(a.cfg, cdp)
			p.scriptPlataforma = scriptAplicativo(a.sistema)
			p.scriptCompras = scriptPopupsCompras
			p.abrirCompras = p.abrirComprasNavegador
			p.esconderCompras = p.esconderComprasNavegador
			p.abrirFora = a.abrirFora
			go a.vigiarJanela(cdp)
			if err := p.Rodar(); err != nil {
				registrarLog("ponte do robô parou: %v", err)
			} else {
				registrarLog("ponte do robô desligada")
			}
			cdp.Fechar()
			a.mu.Lock()
			a.cdp = nil
			a.mu.Unlock()
		}
		select {
		case <-a.saiu:
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

// esperarNavegador: como esperarDevTools, mas desiste na hora se o navegador fechar.
func esperarNavegador(arquivo string, pedida int, espera time.Duration, saiu <-chan struct{}) (string, int, error) {
	limite := time.Now().Add(espera)
	for {
		for _, porta := range []int{portaAtiva(arquivo), pedida} {
			if porta <= 0 {
				continue
			}
			if ws, err := enderecoDevTools(porta, 0); err == nil {
				return ws, porta, nil
			}
		}
		select {
		case <-saiu:
			return "", 0, errors.New("o navegador fechou")
		case <-time.After(300 * time.Millisecond):
		}
		if time.Now().After(limite) {
			return "", 0, errors.New("o navegador não abriu a porta de controle")
		}
	}
}

// encerrarNavegadorDoPerfil fecha os processos do navegador abertos com o perfil do Montzion (só esse perfil: o
// Chrome de sempre da pessoa não é tocado).
func encerrarNavegadorDoPerfil(perfil string) {
	padrao := "--user-data-dir=" + regexp.QuoteMeta(perfil) + "( |$)"
	if exec.Command("pgrep", "-f", "--", padrao).Run() != nil {
		return // nenhum
	}
	registrarLog("havia um navegador do Montzion aberto sem o Montzion; fechando")
	_ = exec.Command("pkill", "-f", "--", padrao).Run()
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		if exec.Command("pgrep", "-f", "--", padrao).Run() != nil {
			return
		}
	}
	_ = exec.Command("pkill", "-9", "-f", "--", padrao).Run()
	time.Sleep(500 * time.Millisecond)
}

// abrirPlataforma: na primeira janela (a página "Abrindo…"), coloca o aviso de aplicativo antes de qualquer página
// e leva até a plataforma. A sessão fica ligada (o aviso vale enquanto ela existir, inclusive ao recarregar).
func (a *appNavegador) abrirPlataforma(cdp *clienteCDP) error {
	alvo, err := primeiraPagina(cdp)
	if err != nil {
		return err
	}
	r, err := cdp.Chamar("", "Target.attachToTarget", mapa{"targetId": alvo, "flatten": true}, 10*time.Second)
	if err != nil {
		return err
	}
	var v struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(r, &v)
	_, _ = cdp.Chamar(v.SessionID, "Page.enable", nil, 10*time.Second)
	if _, err := cdp.Chamar(v.SessionID, "Page.addScriptToEvaluateOnNewDocument", mapa{"source": scriptAplicativo(a.sistema)}, 10*time.Second); err != nil {
		return err
	}
	if _, err := cdp.Chamar(v.SessionID, "Page.navigate", mapa{"url": a.cfg.Plataforma}, 10*time.Second); err != nil {
		return err
	}
	// Janela grande (no Mac, "maximizada" é o tamanho da tela, sem tela cheia).
	if r, err := cdp.Chamar("", "Browser.getWindowForTarget", mapa{"targetId": alvo}, 5*time.Second); err == nil {
		var w struct {
			WindowID int `json:"windowId"`
		}
		if json.Unmarshal(r, &w) == nil && w.WindowID != 0 {
			_, _ = cdp.Chamar("", "Browser.setWindowBounds", mapa{"windowId": w.WindowID, "bounds": mapa{"windowState": "maximized"}}, 5*time.Second)
		}
	}
	return nil
}

func primeiraPagina(cdp *clienteCDP) (string, error) {
	limite := time.Now().Add(15 * time.Second)
	for {
		for _, t := range paginasAbertas(cdp) {
			return t.TargetID, nil
		}
		if time.Now().After(limite) {
			return "", errors.New("o navegador não abriu nenhuma janela")
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func paginasAbertas(cdp *clienteCDP) []infoAlvo {
	r, err := cdp.Chamar("", "Target.getTargets", nil, 5*time.Second)
	if err != nil {
		return nil
	}
	var v struct {
		TargetInfos []infoAlvo `json:"targetInfos"`
	}
	_ = json.Unmarshal(r, &v)
	var paginas []infoAlvo
	for _, t := range v.TargetInfos {
		if t.Type == "page" {
			paginas = append(paginas, t)
		}
	}
	return paginas
}

// vigiarJanela: fechar a janela da plataforma fecha o Montzion (como no Windows). No Mac o navegador continuaria
// aberto sem janela nenhuma; aqui ele é fechado junto, com a janela do Compras.gov.br.
func (a *appNavegador) vigiarJanela(cdp *clienteCDP) {
	viu, semJanela := false, 0
	for {
		select {
		case <-cdp.Fechado:
			return
		case <-time.After(1500 * time.Millisecond):
		}
		tem := false
		for _, t := range paginasAbertas(cdp) {
			if mesmoSite(t.URL, a.cfg.Plataforma) {
				tem = true
			}
		}
		switch {
		case tem:
			viu, semJanela = true, 0
		case viu:
			semJanela++
			if semJanela >= 2 {
				registrarLog("janela da plataforma fechada; fechando o Montzion")
				_, _ = cdp.Chamar("", "Browser.close", nil, 3*time.Second)
				return
			}
		}
	}
}

// focar traz a janela da plataforma para a frente (e, se pedido, abre uma página dela). Devolve false se não deu
// (navegador ainda sem ligação com o Montzion).
func (a *appNavegador) focar(caminho string) bool {
	a.mu.Lock()
	cdp := a.cdp
	a.mu.Unlock()
	if cdp == nil {
		return false
	}
	for _, t := range paginasAbertas(cdp) {
		if !mesmoSite(t.URL, a.cfg.Plataforma) {
			continue
		}
		if caminho != "" {
			if r, err := cdp.Chamar("", "Target.attachToTarget", mapa{"targetId": t.TargetID, "flatten": true}, 5*time.Second); err == nil {
				var v struct {
					SessionID string `json:"sessionId"`
				}
				_ = json.Unmarshal(r, &v)
				_, _ = cdp.Chamar(v.SessionID, "Page.navigate", mapa{"url": strings.TrimRight(a.cfg.Plataforma, "/") + caminho}, 5*time.Second)
				_, _ = cdp.Chamar("", "Target.detachFromTarget", mapa{"sessionId": v.SessionID}, 5*time.Second)
			}
		}
		mostrarJanela(cdp, t.TargetID)
		return true
	}
	// Sem janela da plataforma (fechada há instantes): abre outra.
	_, err := cdp.Chamar("", "Target.createTarget", mapa{"url": strings.TrimRight(a.cfg.Plataforma, "/") + caminho, "newWindow": true}, 5*time.Second)
	return err == nil
}

// mostrarJanela tira a janela do Dock (se minimizada) e a traz para a frente.
func mostrarJanela(cdp *clienteCDP, alvo string) {
	if r, err := cdp.Chamar("", "Browser.getWindowForTarget", mapa{"targetId": alvo}, 5*time.Second); err == nil {
		var w struct {
			WindowID int `json:"windowId"`
			Bounds   struct {
				WindowState string `json:"windowState"`
			} `json:"bounds"`
		}
		if json.Unmarshal(r, &w) == nil && w.WindowID != 0 && w.Bounds.WindowState == "minimized" {
			_, _ = cdp.Chamar("", "Browser.setWindowBounds", mapa{"windowId": w.WindowID, "bounds": mapa{"windowState": "normal"}}, 5*time.Second)
		}
	}
	_, _ = cdp.Chamar("", "Target.activateTarget", mapa{"targetId": alvo}, 5*time.Second)
}

// Pedidos de uma segunda abertura do Montzion: "focar" (trazer para a frente), "abrir <caminho>" (link) e "fechar"
// (a versão nova vai entrar no lugar). focar/abrir respondem "ok <versão> <pid>" quando a janela apareceu ou
// "falha <versão> <pid>" quando o Montzion aberto está sem janela: aí a segunda abertura fecha esse e abre de novo.
const pedidoFechar = "fechar\n"
const pedidoFocar = "focar\n"

func (a *appNavegador) atender(trava net.Listener) {
	for {
		c, err := trava.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			linha, _ := bufio.NewReader(c).ReadString('\n')
			a := a.atual()
			switch {
			case linha == pedidoFechar:
				registrarLog("pedido para fechar (atualização)")
				a.fechar()
				_, _ = c.Write([]byte("ok\n"))
			case linha == pedidoFocar:
				_, _ = c.Write([]byte(respostaFocar(a.focar(""))))
			default:
				if caminho := lerPedidoAbrir(linha); caminho != "" {
					registrarLog("link montzion:// recebido: %s", caminho)
					_, _ = c.Write([]byte(respostaFocar(a.focar(caminho))))
				}
			}
		}(c)
	}
}

// fechar fecha o navegador do Montzion (pelo controle; se não fechar em 8 s, encerra o processo).
func (a *appNavegador) fechar() {
	a.mu.Lock()
	cdp := a.cdp
	a.mu.Unlock()
	if cdp != nil {
		_, _ = cdp.Chamar("", "Browser.close", nil, 3*time.Second)
	}
	select {
	case <-a.saiu:
	case <-time.After(8 * time.Second):
		matarGrupo(a.cmd)
		<-a.saiu
	}
}

func respostaFocar(ok bool) string {
	estado := "ok"
	if !ok {
		estado = "falha"
		registrarLog("pedido para mostrar a janela, mas o navegador está sem ligação com o Montzion")
	}
	return fmt.Sprintf("%s %s %d\n", estado, versao, os.Getpid())
}

// perguntarAberto manda um pedido ao Montzion aberto e devolve a resposta (ok=false se nenhum respondeu).
func perguntarAberto(pedido string, espera time.Duration) (string, bool) {
	c, err := net.DialTimeout("tcp", portaTrava, 2*time.Second)
	if err != nil {
		return "", false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(espera))
	if _, err := c.Write([]byte(pedido)); err != nil {
		return "", false
	}
	resposta, _ := bufio.NewReader(c).ReadString('\n')
	resposta = strings.TrimSpace(resposta)
	return resposta, resposta != ""
}

// abertoRespondeuBem: a resposta de focar/abrir diz que a janela apareceu, na mesma versão deste programa.
func abertoRespondeuBem(resposta string) bool {
	campos := strings.Fields(resposta)
	return len(campos) >= 2 && campos[0] == "ok" && campos[1] == versao
}

// mandarPedido envia um pedido ao Montzion aberto e espera a resposta (se houver). Devolve false se nenhum respondeu.
func mandarPedido(pedido string, espera time.Duration) bool {
	c, err := net.DialTimeout("tcp", portaTrava, 2*time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(espera))
	if _, err := c.Write([]byte(pedido)); err != nil {
		return false
	}
	if pedido == pedidoFechar {
		resposta, _ := bufio.NewReader(c).ReadString('\n')
		return resposta == "ok\n"
	}
	return true
}

// janelaNovaDaPlataforma: no Chrome em modo aplicativo, cada link da plataforma com target=_blank (ou window.open)
// abria OUTRA janela do Chrome — no Mac elas iam se acumulando e pesando o computador. Como o Windows faz com a
// janela própria: página da plataforma abre na própria janela; site de fora (PNCP, portais, WhatsApp) vai para o
// navegador padrão da pessoa. Janelas do gov.br/Compras.gov.br (precisam da sessão do Montzion) e arquivos
// (blob:, data:) continuam abrindo. Devolve true quando a janela nova foi tratada aqui (e fechada).
func (p *ponte) janelaNovaDaPlataforma(metodo string, t infoAlvo) bool {
	if t.Type != "page" {
		return false
	}
	p.mu.Lock()
	if p.novasJanela == nil {
		p.novasJanela = map[string]bool{}
	}
	if metodo == "Target.targetCreated" {
		abridor := p.alvos[t.OpenerID]
		if t.OpenerID == "" || abridor == nil || abridor.tipo != "plataforma" {
			p.mu.Unlock()
			return false
		}
		p.novasJanela[t.TargetID] = true
	} else if !p.novasJanela[t.TargetID] {
		p.mu.Unlock()
		return false
	}
	// Ainda sem endereço (about:blank): espera o próximo aviso, com o endereço de verdade.
	if t.URL == "" || strings.HasPrefix(t.URL, "about:") {
		p.mu.Unlock()
		return true
	}
	delete(p.novasJanela, t.TargetID)
	var plataforma *sessaoAlvo
	for _, a := range p.alvos {
		if a.tipo == "plataforma" {
			plataforma = a
			break
		}
	}
	p.mu.Unlock()
	u, err := url.Parse(t.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false // arquivo (blob:, data:) ou outro esquema: deixa abrir
	}
	if p.tipoDe(t.URL) != "" && p.tipoDe(t.URL) != "plataforma" {
		return false // gov.br / Compras.gov.br: continua numa janela do Montzion, com a sessão
	}
	fechar := func() {
		go func() { _, _ = p.cdp.Chamar("", "Target.closeTarget", mapa{"targetId": t.TargetID}, 5*time.Second) }()
	}
	if p.tipoDe(t.URL) == "plataforma" {
		if plataforma != nil {
			registrarLog("janela nova da plataforma aberta na própria janela: %s", semValores(t.URL))
			go func() {
				_, _ = p.cdp.Chamar(plataforma.sessao, "Page.navigate", mapa{"url": t.URL}, 10*time.Second)
				mostrarJanela(p.cdp, plataforma.alvo)
			}()
			fechar()
			return true
		}
		return false
	}
	registrarLog("link externo aberto no navegador padrão: %s", semValores(t.URL))
	p.abrirFora(t.URL)
	fechar()
	return true
}

// Janela do Compras.gov.br no modo navegador: abre (ou traz para a frente) a janela do login/sala de disputa.
func (p *ponte) abrirComprasNavegador() bool {
	forcar := recarregarComprasForcado.Swap(false)
	seFechada := recarregarComprasSeFechada.Swap(false)
	a := p.sessaoLogada(false)
	if a == nil {
		if lista := p.janelasCompras("compras", "portal", "login"); len(lista) > 0 {
			a = lista[0]
		}
	}
	if a != nil {
		parada := a.url == "" || strings.HasPrefix(a.url, "chrome-error:") || strings.HasPrefix(a.url, "about:")
		if forcar || (seFechada && parada) {
			registrarLog("janela do Compras.gov.br: abrindo a página de login de novo (antes em %s)", semValores(a.url))
			_, _ = p.cdp.Chamar(a.sessao, "Page.navigate", mapa{"url": p.cfg.paginaLogin()}, 10*time.Second)
		}
		mostrarJanela(p.cdp, a.alvo)
		return true
	}
	if _, err := p.cdp.Chamar("", "Target.createTarget", mapa{"url": p.cfg.paginaLogin(), "newWindow": true}, 10*time.Second); err != nil {
		registrarLog("janela do Compras.gov.br: %v", err)
		return false
	}
	return true
}

// Depois do login, as janelas do Compras.gov.br vão para o Dock (minimizadas); o robô continua usando a sessão delas.
// A janela da plataforma nunca é minimizada (mesmo se o Compras abriu como aba dela).
func (p *ponte) esconderComprasNavegador() {
	janelaDe := func(alvo string) int {
		r, err := p.cdp.Chamar("", "Browser.getWindowForTarget", mapa{"targetId": alvo}, 5*time.Second)
		if err != nil {
			return 0
		}
		var w struct {
			WindowID int `json:"windowId"`
		}
		_ = json.Unmarshal(r, &w)
		return w.WindowID
	}
	daPlataforma := map[int]bool{}
	for _, a := range p.janelasCompras("plataforma") {
		if id := janelaDe(a.alvo); id != 0 {
			daPlataforma[id] = true
		}
	}
	feitas := map[int]bool{}
	for _, a := range p.janelasCompras("compras", "portal", "login") {
		id := janelaDe(a.alvo)
		if id == 0 || daPlataforma[id] || feitas[id] {
			continue
		}
		feitas[id] = true
		if _, err := p.cdp.Chamar("", "Browser.setWindowBounds", mapa{"windowId": id, "bounds": mapa{"windowState": "minimized"}}, 5*time.Second); err != nil {
			registrarLog("janela do Compras.gov.br: não minimizou: %v", err)
		}
	}
	if len(feitas) == 0 {
		registrarLog("janela do Compras.gov.br: nenhuma janela separada para minimizar")
	}
	// A plataforma volta para a frente.
	for _, a := range p.janelasCompras("plataforma") {
		_, _ = p.cdp.Chamar("", "Target.activateTarget", mapa{"targetId": a.alvo}, 5*time.Second)
		break
	}
}
