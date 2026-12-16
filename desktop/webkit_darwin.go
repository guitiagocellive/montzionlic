//go:build darwin

package main

// Montzion no Mac como aplicativo de verdade: janela própria do sistema (AppKit) com o motor de páginas do próprio Mac
// (WebKit, o mesmo do Safari), como o Windows usa o WebView2. Sem Chrome nenhum: um ícone só no Dock, nome e menus do
// Montzion. Feito em Go puro (purego/objc chama as bibliotecas do sistema), por isso compila fora do Mac.
//
// O robô usa a mesma ponte do Windows: o emulador do protocolo (cdp_nativo.go) atende os comandos dela com estas
// janelas (motorWeb). A janela do Compras.gov.br é uma segunda janela, que some depois do login (o robô segue com
// ela escondida), como no Windows.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"structs"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() {
	// O AppKit só funciona no processo principal do sistema (a primeira linha de execução).
	runtime.LockOSThread()
}

type nsPoint struct {
	_    structs.HostLayout
	X, Y float64
}

type nsSize struct {
	_             structs.HostLayout
	Width, Height float64
}

type nsRect struct {
	_      structs.HostLayout
	Origin nsPoint
	Size   nsSize
}

func retangulo(x, y, w, h float64) nsRect {
	return nsRect{Origin: nsPoint{X: x, Y: y}, Size: nsSize{Width: w, Height: h}}
}

// ---------- ajudas do Objective-C ----------

func sel(nome string) objc.SEL { return objc.RegisterName(nome) }

func classe(nome string) objc.ID { return objc.ID(objc.GetClass(nome)) }

func nsTexto(s string) objc.ID {
	return classe("NSString").Send(sel("stringWithUTF8String:"), s)
}

func textoC(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// textoGo: o texto de um NSString (ou a descrição de outro objeto).
func textoGo(o objc.ID) string {
	if o == 0 {
		return ""
	}
	if !objc.Send[bool](o, sel("isKindOfClass:"), classe("NSString")) {
		o = o.Send(sel("description"))
		if o == 0 {
			return ""
		}
	}
	return textoC(objc.Send[*byte](o, sel("UTF8String")))
}

func nsURL(s string) objc.ID { return classe("NSURL").Send(sel("URLWithString:"), nsTexto(s)) }

func enderecoDe(u objc.ID) string {
	if u == 0 {
		return ""
	}
	return textoGo(u.Send(sel("absoluteString")))
}

func responde(o objc.ID, seletor string) bool {
	return o != 0 && objc.Send[bool](o, sel("respondsToSelector:"), sel(seletor))
}

// chamarBloco chama um bloco recebido do sistema (o "completionHandler" dos métodos de delegado). O endereço da função
// fica no terceiro campo do bloco (isa, flags+reservado, invoke).
func chamarBloco(b objc.ID, args ...uintptr) {
	if b == 0 {
		return
	}
	campos := *(**[3]uintptr)(unsafe.Pointer(&b))
	purego.SyscallN(campos[2], append([]uintptr{uintptr(b)}, args...)...)
}

func simNao(v bool) uintptr {
	if v {
		return 1
	}
	return 0
}

// ---------- tarefas na linha principal (o AppKit só aceita chamadas dela) ----------

var (
	filaMu       sync.Mutex
	fila         = map[uintptr]func(){}
	filaSeq      uintptr
	dispatchFunc uintptr
	filaMain     uintptr
	trampolim    uintptr
)

func prepararFilaPrincipal() error {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	if dispatchFunc, err = purego.Dlsym(lib, "dispatch_async_f"); err != nil {
		return err
	}
	if filaMain, err = purego.Dlsym(lib, "_dispatch_main_q"); err != nil {
		return err
	}
	trampolim = purego.NewCallback(func(ctx uintptr) uintptr {
		filaMu.Lock()
		f := fila[ctx]
		delete(fila, ctx)
		filaMu.Unlock()
		if f != nil {
			protegido("tarefa", f)
		}
		return 0
	})
	return nil
}

// recuperar: erro no Go dentro de um método chamado pelo Mac vira uma linha no registro em vez de derrubar o Montzion.
func recuperar(onde string) {
	if r := recover(); r != nil {
		registrarLog("janela do Mac: erro em %s: %v", onde, r)
	}
}

func protegido(onde string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			registrarLog("janela do Mac: erro em %s: %v", onde, r)
		}
	}()
	f()
}

func emPrincipal() bool { return objc.Send[bool](classe("NSThread"), sel("isMainThread")) }

// naPrincipal agenda f na linha principal (sem esperar).
func naPrincipal(f func()) {
	filaMu.Lock()
	filaSeq++
	id := filaSeq
	fila[id] = f
	filaMu.Unlock()
	purego.SyscallN(dispatchFunc, filaMain, id, trampolim)
}

// naPrincipalEsperar roda f na linha principal e espera terminar.
func naPrincipalEsperar(f func()) {
	if emPrincipal() {
		protegido("tarefa", f)
		return
	}
	feito := make(chan struct{})
	naPrincipal(func() {
		defer close(feito)
		f()
	})
	<-feito
}

// ---------- o aplicativo ----------

type janelaMac struct {
	id      string
	tipo    string // "plataforma", "compras" ou "popup"
	janela  objc.ID
	web     objc.ID
	ucc     objc.ID // WKUserContentController (compartilhado com os pop-ups abertos por esta janela)
	url     string
	abridor string
}

type mensagemPagina struct {
	janela, texto string
}

type appMac struct {
	cfg        configPonte
	caminho    string
	mu         sync.Mutex
	janelas    map[string]*janelaMac
	seq        int
	emu        *emuladorCDP
	delegado   objc.ID
	pool       objc.ID
	downloads  map[objc.ID]string
	atividade  objc.ID
	mensagens  chan mensagemPagina
	baixarOK   bool // o macOS tem downloads no WebKit (11.3 ou mais novo)
	falhas     map[string]int
	identidade objc.ID // certificado digital escolhido para o login do gov.br (até fechar o Montzion)
}

var appNativo *appMac

func (a *appMac) janela(id string) *janelaMac {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.janelas[id]
}

func (a *appMac) daWeb(web objc.ID) *janelaMac {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.janelas {
		if j.web == web {
			return j
		}
	}
	return nil
}

func (a *appMac) daJanela(w objc.ID) *janelaMac {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.janelas {
		if j.janela == w {
			return j
		}
	}
	return nil
}

func (a *appMac) doTipo(tipo string) *janelaMac {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.janelas {
		if j.tipo == tipo {
			return j
		}
	}
	return nil
}

func (j *janelaMac) info() janelaWebInfo {
	return janelaWebInfo{ID: j.id, URL: j.url, Abridor: j.abridor}
}

// ---------- motorWeb (para o emulador do protocolo) ----------

func (a *appMac) Janelas() []janelaWebInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	lista := make([]janelaWebInfo, 0, len(a.janelas))
	for _, j := range a.janelas {
		lista = append(lista, j.info())
	}
	return lista
}

var errJanelaFechada = errors.New("a janela foi fechada")

func (a *appMac) Navegar(id, endereco string) error {
	j := a.janela(id)
	if j == nil {
		return errJanelaFechada
	}
	naPrincipal(func() { carregar(j.web, endereco) })
	return nil
}

func (a *appMac) Recarregar(id string) error {
	j := a.janela(id)
	if j == nil {
		return errJanelaFechada
	}
	naPrincipal(func() { j.web.Send(sel("reload")) })
	return nil
}

type resultadoJS struct {
	texto   string
	excecao string
}

func textoErroJS(erro objc.ID) string {
	if erro == 0 {
		return ""
	}
	if info := erro.Send(sel("userInfo")); info != 0 {
		if m := info.Send(sel("objectForKey:"), nsTexto("WKJavaScriptExceptionMessage")); m != 0 {
			return textoGo(m)
		}
	}
	return textoGo(erro.Send(sel("localizedDescription")))
}

func (a *appMac) Avaliar(id, expressao string, aguardar bool, espera time.Duration) (json.RawMessage, string, error) {
	j := a.janela(id)
	if j == nil {
		return nil, "", errJanelaFechada
	}
	expr := strings.TrimSpace(expressao)
	for strings.HasSuffix(expr, ";") {
		expr = strings.TrimSpace(strings.TrimSuffix(expr, ";"))
	}
	corpo := "const __montzion = await (\n" + expr + "\n);\nreturn JSON.stringify({ v: __montzion === undefined ? null : __montzion });"
	res := make(chan resultadoJS, 1)
	naPrincipal(func() {
		bloco := objc.NewBlock(func(_ objc.Block, valor objc.ID, erro objc.ID) {
			r := resultadoJS{}
			if erro != 0 {
				r.excecao = textoErroJS(erro)
			} else {
				r.texto = textoGo(valor)
			}
			select {
			case res <- r:
			default:
			}
		})
		mundo := classe("WKContentWorld").Send(sel("pageWorld"))
		j.web.Send(sel("callAsyncJavaScript:arguments:inFrame:inContentWorld:completionHandler:"), nsTexto(corpo), objc.ID(0), objc.ID(0), mundo, bloco)
		bloco.Release()
	})
	var r resultadoJS
	select {
	case r = <-res:
	case <-time.After(espera):
		return nil, "", errors.New("a página não respondeu a tempo")
	}
	if r.excecao != "" {
		if strings.Contains(r.excecao, "SyntaxError") {
			return a.avaliarSimples(j, expressao, espera)
		}
		return nil, r.excecao, nil
	}
	var v struct {
		V json.RawMessage `json:"v"`
	}
	if json.Unmarshal([]byte(r.texto), &v) != nil {
		return json.RawMessage("null"), "", nil
	}
	return v.V, "", nil
}

// avaliarSimples: script que não é uma expressão (vários comandos): roda como está, sem esperar promessa.
func (a *appMac) avaliarSimples(j *janelaMac, script string, espera time.Duration) (json.RawMessage, string, error) {
	res := make(chan resultadoJS, 1)
	naPrincipal(func() {
		bloco := objc.NewBlock(func(_ objc.Block, valor objc.ID, erro objc.ID) {
			r := resultadoJS{}
			if erro != 0 {
				r.excecao = textoErroJS(erro)
			} else if valor != 0 {
				r.texto = textoGo(valor)
			}
			select {
			case res <- r:
			default:
			}
		})
		j.web.Send(sel("evaluateJavaScript:completionHandler:"), nsTexto(script), bloco)
		bloco.Release()
	})
	select {
	case r := <-res:
		if r.excecao != "" {
			return nil, r.excecao, nil
		}
		b, _ := json.Marshal(r.texto)
		return b, "", nil
	case <-time.After(espera):
		return nil, "", errors.New("a página não respondeu a tempo")
	}
}

func scriptUsuario(ucc objc.ID, fonte string, soPrincipal bool) {
	s := classe("WKUserScript").Send(sel("alloc")).Send(sel("initWithSource:injectionTime:forMainFrameOnly:"), nsTexto(fonte), 0, soPrincipal)
	ucc.Send(sel("addUserScript:"), s)
}

func (a *appMac) ScriptNovo(id, fonte string) error {
	j := a.janela(id)
	if j == nil {
		return errJanelaFechada
	}
	naPrincipalEsperar(func() { scriptUsuario(j.ucc, fonte, false) })
	return nil
}

func (a *appMac) LimparCache() error {
	feito := make(chan struct{}, 1)
	naPrincipal(func() {
		tipos := classe("NSSet").Send(sel("setWithObject:"), nsTexto("WKWebsiteDataTypeDiskCache")).Send(sel("setByAddingObject:"), nsTexto("WKWebsiteDataTypeMemoryCache"))
		bloco := objc.NewBlock(func(_ objc.Block) {
			select {
			case feito <- struct{}{}:
			default:
			}
		})
		classe("WKWebsiteDataStore").Send(sel("defaultDataStore")).Send(sel("removeDataOfTypes:modifiedSince:completionHandler:"), tipos, classe("NSDate").Send(sel("distantPast")), bloco)
		bloco.Release()
	})
	select {
	case <-feito:
	case <-time.After(15 * time.Second):
	}
	return nil
}

func (a *appMac) Ativar(id string) error {
	j := a.janela(id)
	if j == nil {
		return errJanelaFechada
	}
	naPrincipal(func() { mostrarJanelaMac(j.janela) })
	return nil
}

func (a *appMac) Fechar(id string) error {
	j := a.janela(id)
	if j == nil {
		return errJanelaFechada
	}
	naPrincipal(func() {
		if j.tipo == "popup" {
			j.janela.Send(sel("close"))
		} else {
			j.janela.Send(sel("orderOut:"), objc.ID(0))
		}
	})
	return nil
}

func (a *appMac) CriarJanela(endereco string) (string, error) {
	var id string
	naPrincipalEsperar(func() { id = a.abrirJanelaCompras(endereco).id })
	return id, nil
}

func (a *appMac) Sair() {
	naPrincipal(func() { classe("NSApplication").Send(sel("sharedApplication")).Send(sel("terminate:"), objc.ID(0)) })
}

// ---------- janelas ----------

func mostrarJanelaMac(w objc.ID) {
	if objc.Send[bool](w, sel("isMiniaturized")) {
		w.Send(sel("deminiaturize:"), objc.ID(0))
	}
	w.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	classe("NSApplication").Send(sel("sharedApplication")).Send(sel("activateIgnoringOtherApps:"), true)
}

func carregar(web objc.ID, endereco string) {
	u := nsURL(endereco)
	if u == 0 {
		registrarLog("janela do Mac: endereço inválido: %s", semValores(endereco))
		return
	}
	web.Send(sel("loadRequest:"), classe("NSURLRequest").Send(sel("requestWithURL:"), u))
}

// configuração nova de página (cada janela principal tem a sua: scripts e canal de mensagens próprios). Os dados
// (login, cookies) são os mesmos em todas: o armazenamento padrão do aplicativo.
func (a *appMac) novaConfiguracao() objc.ID {
	conf := classe("WKWebViewConfiguration").Send(sel("alloc")).Send(sel("init"))
	ucc := classe("WKUserContentController").Send(sel("alloc")).Send(sel("init"))
	ucc.Send(sel("addScriptMessageHandler:name:"), a.delegado, nsTexto(nomeCanalNativo))
	conf.Send(sel("setUserContentController:"), ucc)
	conf.Send(sel("setProcessPool:"), a.pool)
	conf.Send(sel("setWebsiteDataStore:"), classe("WKWebsiteDataStore").Send(sel("defaultDataStore")))
	// Como o Safari (sem isso alguns sites tratam como navegador desconhecido).
	conf.Send(sel("setApplicationNameForUserAgent:"), nsTexto("Version/18.0 Safari/605.1.15"))
	prefs := conf.Send(sel("preferences"))
	prefs.Send(sel("setJavaScriptCanOpenWindowsAutomatically:"), true)
	// A janela do Compras.gov.br trabalha escondida: o WebKit não pode congelar a página dela (macOS 14+).
	if responde(prefs, "setInactiveSchedulingPolicy:") {
		prefs.Send(sel("setInactiveSchedulingPolicy:"), 2) // WKInactiveSchedulingPolicyNone
	}
	return conf
}

func (a *appMac) novaWeb(conf objc.ID, quadro nsRect) objc.ID {
	web := classe("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), quadro, conf)
	web.Send(sel("setNavigationDelegate:"), a.delegado)
	web.Send(sel("setUIDelegate:"), a.delegado)
	web.Send(sel("setAutoresizingMask:"), uint(18)) // largura e altura acompanham a janela
	if responde(web, "setInspectable:") {
		web.Send(sel("setInspectable:"), true) // dá para inspecionar pelo Safari (suporte)
	}
	return web
}

func (a *appMac) novaJanelaCocoa(titulo string, r nsRect) objc.ID {
	w := classe("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), r, uint(15), uint(2), false)
	w.Send(sel("setReleasedWhenClosed:"), false)
	w.Send(sel("setTitle:"), nsTexto(titulo))
	w.Send(sel("setDelegate:"), a.delegado)
	w.Send(sel("setMinSize:"), nsSize{Width: 720, Height: 480})
	return w
}

func (a *appMac) registrar(tipo string, w, web, ucc objc.ID, abridor string) *janelaMac {
	a.mu.Lock()
	a.seq++
	j := &janelaMac{id: strconv.Itoa(a.seq), tipo: tipo, janela: w, web: web, ucc: ucc, abridor: abridor}
	a.janelas[j.id] = j
	a.mu.Unlock()
	a.emu.JanelaCriada(j.info())
	return j
}

func (a *appMac) abrirPlataforma(endereco string) *janelaMac {
	r := retangulo(80, 80, 1360, 880)
	if tela := classe("NSScreen").Send(sel("mainScreen")); tela != 0 {
		r = objc.Send[nsRect](tela, sel("visibleFrame"))
	}
	conf := a.novaConfiguracao()
	ucc := conf.Send(sel("userContentController"))
	// A plataforma sabe que está no aplicativo antes de qualquer script dela (a página Disputas usa isso).
	scriptUsuario(ucc, scriptAplicativo("mac"), true)
	w := a.novaJanelaCocoa(nomeApp, r)
	web := a.novaWeb(conf, retangulo(0, 0, r.Size.Width, r.Size.Height))
	w.Send(sel("setContentView:"), web)
	w.Send(sel("setFrame:display:"), r, true)
	w.Send(sel("setFrameAutosaveName:"), nsTexto("MontzionPrincipal"))
	j := a.registrar("plataforma", w, web, ucc, "")
	carregar(web, endereco)
	mostrarJanelaMac(w)
	return j
}

// abrirJanelaCompras: a janela do login do gov.br e da sala de disputa (do tamanho de uma janela de login, no centro).
func (a *appMac) abrirJanelaCompras(endereco string) *janelaMac {
	conf := a.novaConfiguracao()
	ucc := conf.Send(sel("userContentController"))
	scriptUsuario(ucc, scriptPopupsCompras, false)
	r := retangulo(0, 0, 1000, 760)
	w := a.novaJanelaCocoa(nomeApp+" — Entrar com gov.br (Compras.gov.br)", r)
	web := a.novaWeb(conf, r)
	w.Send(sel("setContentView:"), web)
	w.Send(sel("center"))
	j := a.registrar("compras", w, web, ucc, "")
	carregar(web, endereco)
	mostrarJanelaMac(w)
	return j
}

// abrirCompras (ponte): abre ou traz para a frente a janela do Compras.gov.br; recarrega o login quando pedido.
func (a *appMac) abrirCompras() bool {
	forcar := recarregarComprasForcado.Swap(false)
	seFechada := recarregarComprasSeFechada.Swap(false)
	naPrincipalEsperar(func() {
		j := a.doTipo("compras")
		if j == nil {
			a.abrirJanelaCompras(a.cfg.paginaLogin())
			return
		}
		visivel := objc.Send[bool](j.janela, sel("isVisible"))
		parada := j.url == "" || strings.HasPrefix(j.url, "about:")
		if forcar || (seFechada && (!visivel || parada)) {
			registrarLog("janela do Compras.gov.br: abrindo a página de login de novo (antes em %s)", semValores(j.url))
			carregar(j.web, a.cfg.paginaLogin())
		}
		mostrarJanelaMac(j.janela)
	})
	return true
}

func (a *appMac) esconderCompras() {
	naPrincipal(func() {
		if j := a.doTipo("compras"); j != nil {
			j.janela.Send(sel("orderOut:"), objc.ID(0))
		}
	})
}

// verEnderecos: avisa a ponte quando o endereço de uma janela muda (inclusive dentro da página, sem carregar de novo).
func (a *appMac) verEnderecos() {
	a.mu.Lock()
	lista := make([]*janelaMac, 0, len(a.janelas))
	for _, j := range a.janelas {
		lista = append(lista, j)
	}
	a.mu.Unlock()
	for _, j := range lista {
		u := enderecoDe(j.web.Send(sel("URL")))
		if u == "" || u == j.url {
			continue
		}
		a.mu.Lock()
		j.url = u
		a.mu.Unlock()
		a.emu.JanelaMudou(j.info())
		if j.tipo == "plataforma" {
			if t := textoGo(j.web.Send(sel("title"))); t != "" {
				j.janela.Send(sel("setTitle:"), nsTexto(t))
			}
		}
	}
}

func (a *appMac) fechouJanela(j *janelaMac) {
	a.mu.Lock()
	delete(a.janelas, j.id)
	a.mu.Unlock()
	a.emu.JanelaFechada(j.id)
}

// interno: endereço que fica dentro do aplicativo (o resto abre no navegador padrão, como no Windows).
func (a *appMac) interno(endereco string) bool {
	u, err := url.Parse(endereco)
	if err != nil {
		return true
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return true // blob:, data:, about: (prévias de PDF e arquivos gerados na plataforma)
	}
	return mesmoSite(endereco, a.cfg.Plataforma)
}

func ehGovBr(endereco string, cfg configPonte) bool {
	u, err := url.Parse(endereco)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.HasSuffix(u.Hostname(), ".gov.br") || mesmoSite(endereco, cfg.Compras)
}

// paginaSemConexao: a página não carregou (sem internet, site fora do ar): tenta de novo sozinha.
func paginaSemConexao(destino, motivo string) string {
	return `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><title>Sem conexão</title><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f4f5f7;color:#1f2933;font:15px/1.5 -apple-system,system-ui,sans-serif}
.c{max-width:520px;padding:28px 32px;border-radius:18px;background:#fff;box-shadow:0 12px 40px rgba(0,0,0,.08)}
h1{font-size:20px;margin:0 0 8px}p{color:#52606d}button{font:inherit;font-weight:600;padding:9px 18px;border-radius:999px;border:0;background:#1d4ed8;color:#fff;cursor:pointer}
</style></head><body><div class="c"><h1>A página não carregou</h1><p>` + htmlEscapar(motivo) + `</p><p>Tentando de novo em <b id="s">15</b> s.</p>
<button id="b">Tentar agora</button> <button id="g" style="background:#e5e7eb;color:#1f2933">Copiar diagnóstico</button>
<p id="ok" style="display:none;color:#15803d">Diagnóstico copiado. Cole na conversa com o suporte.</p></div><script>var d=` + jsTexto(destino) + `,s=15;function ir(){location.href=d}document.getElementById("b").onclick=ir;
document.getElementById("g").onclick=function(){s=999;try{window.webkit.messageHandlers.` + nomeCanalNativo + `.postMessage(JSON.stringify({tipo:"diagnostico"}));document.getElementById("ok").style.display="block"}catch(e){}};
setInterval(function(){s--;if(s<=0){ir();s=999}else document.getElementById("s").textContent=s},1000);</script></body></html>`
}

func htmlEscapar(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// ---------- caixas de diálogo ----------

func caixaAlerta(texto string, botoes ...string) int {
	alerta := classe("NSAlert").Send(sel("new"))
	alerta.Send(sel("setMessageText:"), nsTexto(texto))
	for _, b := range botoes {
		alerta.Send(sel("addButtonWithTitle:"), nsTexto(b))
	}
	return objc.Send[int](alerta, sel("runModal")) // 1000 = primeiro botão
}

func caixaTexto(pergunta, padrao string) (string, bool) {
	alerta := classe("NSAlert").Send(sel("new"))
	alerta.Send(sel("setMessageText:"), nsTexto(pergunta))
	alerta.Send(sel("addButtonWithTitle:"), nsTexto("OK"))
	alerta.Send(sel("addButtonWithTitle:"), nsTexto("Cancelar"))
	campo := classe("NSTextField").Send(sel("alloc")).Send(sel("initWithFrame:"), retangulo(0, 0, 340, 24))
	campo.Send(sel("setStringValue:"), nsTexto(padrao))
	alerta.Send(sel("setAccessoryView:"), campo)
	alerta.Send(sel("layout"))
	alerta.Send(sel("window")).Send(sel("setInitialFirstResponder:"), campo)
	if objc.Send[int](alerta, sel("runModal")) != 1000 {
		return "", false
	}
	return textoGo(campo.Send(sel("stringValue"))), true
}

// ---------- downloads ----------

func nomeLivre(pasta, nome string) string {
	nome = strings.Map(func(r rune) rune {
		if r == '/' || r == ':' || r < 32 {
			return '-'
		}
		return r
	}, strings.TrimSpace(nome))
	if nome == "" || nome == "." || nome == ".." {
		nome = "arquivo"
	}
	ext := filepath.Ext(nome)
	base := strings.TrimSuffix(nome, ext)
	destino := filepath.Join(pasta, nome)
	for i := 1; existe(destino) && i < 1000; i++ {
		destino = filepath.Join(pasta, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
	return destino
}

// ---------- classe de delegado (navegação, interface, mensagens, downloads, janelas, aplicativo, menus) ----------

func (a *appMac) registrarClasse() (objc.Class, error) {
	metodos := []objc.MethodDef{
		// Aplicativo
		{Cmd: sel("applicationDidFinishLaunching:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			defer recuperar("delegado")
			protegido("abertura", a.aoAbrir)
		}},
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ bool) bool {
			defer recuperar("delegado")
			if j := a.doTipo("plataforma"); j != nil {
				mostrarJanelaMac(j.janela)
			}
			return true
		}},
		{Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool {
			defer recuperar("delegado")
			return false
		}},
		{Cmd: sel("applicationWillTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			defer recuperar("delegado")
			_ = os.Remove(marcaNativo()) // fechou direito (não conta como queda)
			registrarLog("Montzion fechado")
		}},
		{Cmd: sel("application:openURLs:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, urls objc.ID) {
			defer recuperar("delegado")
			n := objc.Send[uint](urls, sel("count"))
			for i := uint(0); i < n; i++ {
				link := enderecoDe(urls.Send(sel("objectAtIndex:"), i))
				if caminho := caminhoDoLink([]string{link}); caminho != "" {
					registrarLog("link montzion:// recebido: %s", caminho)
					if j := a.doTipo("plataforma"); j != nil {
						carregar(j.web, endereco+caminho)
						mostrarJanelaMac(j.janela)
					} else {
						a.caminho = caminho
					}
				}
			}
		}},
		// Menus
		{Cmd: sel("recarregar:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			defer recuperar("delegado")
			chave := classe("NSApplication").Send(sel("sharedApplication")).Send(sel("keyWindow"))
			if j := a.daJanela(chave); j != nil {
				j.web.Send(sel("reload"))
			}
		}},
		{Cmd: sel("mostrarCompras:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			defer recuperar("delegado")
			go a.abrirCompras()
		}},
		{Cmd: sel("copiarDiagnostico:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			defer recuperar("delegado")
			go a.copiarDiagnostico("pedido pelo menu Ajuda")
		}},
		// Janelas
		{Cmd: sel("windowShouldClose:"), Fn: func(_ objc.ID, _ objc.SEL, w objc.ID) bool {
			defer recuperar("delegado")
			if j := a.daJanela(w); j != nil && j.tipo == "compras" {
				w.Send(sel("orderOut:"), objc.ID(0)) // fecha só da tela: a sessão continua para o robô
				return false
			}
			return true
		}},
		{Cmd: sel("windowWillClose:"), Fn: func(_ objc.ID, _ objc.SEL, aviso objc.ID) {
			defer recuperar("delegado")
			j := a.daJanela(aviso.Send(sel("object")))
			if j == nil {
				return
			}
			if j.tipo == "plataforma" {
				// Fechar a janela da plataforma fecha o Montzion (como no Windows).
				classe("NSApplication").Send(sel("sharedApplication")).Send(sel("terminate:"), objc.ID(0))
				return
			}
			a.fechouJanela(j)
		}},
		// Navegação
		{Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, web, acao, bloco objc.ID) {
			defer recuperar("delegado")
			politica := uintptr(1) // permitir
			defer func() { chamarBloco(bloco, politica) }()
			endereco := enderecoDe(acao.Send(sel("request")).Send(sel("URL")))
			quadro := acao.Send(sel("targetFrame"))
			principal := quadro != 0 && objc.Send[bool](quadro, sel("isMainFrame"))
			if a.baixarOK && responde(acao, "shouldPerformDownload") && objc.Send[bool](acao, sel("shouldPerformDownload")) {
				politica = 2 // baixar
				return
			}
			if j := a.daWeb(web); j != nil && j.tipo == "plataforma" && principal && !a.interno(endereco) {
				// Link de outro site na própria janela: vai para o navegador padrão (a plataforma não some do aplicativo).
				abrirNoNavegador(endereco)
				politica = 0
			}
		}},
		{Cmd: sel("webView:decidePolicyForNavigationResponse:decisionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, resposta, bloco objc.ID) {
			defer recuperar("delegado")
			politica := uintptr(1)
			defer func() { chamarBloco(bloco, politica) }()
			if !a.baixarOK {
				return
			}
			pode := objc.Send[bool](resposta, sel("canShowMIMEType"))
			anexo := false
			if r := resposta.Send(sel("response")); responde(r, "valueForHTTPHeaderField:") {
				cd := strings.ToLower(strings.TrimSpace(textoGo(r.Send(sel("valueForHTTPHeaderField:"), nsTexto("Content-Disposition")))))
				anexo = strings.HasPrefix(cd, "attachment")
			}
			if !pode || anexo {
				politica = 2
			}
		}},
		{Cmd: sel("webView:navigationAction:didBecomeDownload:"), Fn: func(self objc.ID, _ objc.SEL, _, _, download objc.ID) {
			defer recuperar("delegado")
			download.Send(sel("setDelegate:"), self)
		}},
		{Cmd: sel("webView:navigationResponse:didBecomeDownload:"), Fn: func(self objc.ID, _ objc.SEL, _, _, download objc.ID) {
			defer recuperar("delegado")
			download.Send(sel("setDelegate:"), self)
		}},
		{Cmd: sel("webView:didCommitNavigation:"), Fn: func(_ objc.ID, _ objc.SEL, _, _ objc.ID) {
			defer recuperar("delegado")
			a.verEnderecos()
		}},
		{Cmd: sel("webView:didFinishNavigation:"), Fn: func(_ objc.ID, _ objc.SEL, web, _ objc.ID) {
			defer recuperar("delegado")
			a.verEnderecos()
			if j := a.daWeb(web); j != nil {
				a.mu.Lock()
				delete(a.falhas, j.id)
				a.mu.Unlock()
			}
		}},
		{Cmd: sel("webView:didFailProvisionalNavigation:withError:"), Fn: func(_ objc.ID, _ objc.SEL, web, _, erro objc.ID) {
			defer recuperar("delegado")
			a.falhouNavegacao(web, erro)
		}},
		{Cmd: sel("webView:didReceiveAuthenticationChallenge:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, desafio, bloco objc.ID) {
			defer recuperar("delegado")
			defer func() {
				if r := recover(); r != nil {
					registrarLog("certificado: erro %v; seguindo o padrão do sistema", r)
					chamarBloco(bloco, desafioPadrao, 0)
				}
			}()
			a.desafioCertificado(desafio, bloco)
		}},
		{Cmd: sel("webViewWebContentProcessDidTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, web objc.ID) {
			defer recuperar("delegado")
			registrarLog("janela do Mac: a página parou (processo do WebKit); recarregando")
			web.Send(sel("reload"))
		}},
		// Interface
		{Cmd: sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"), Fn: func(_ objc.ID, _ objc.SEL, web, conf, acao, _ objc.ID) objc.ID {
			defer recuperar("delegado")
			return a.janelaNova(web, conf, acao)
		}},
		{Cmd: sel("webViewDidClose:"), Fn: func(_ objc.ID, _ objc.SEL, web objc.ID) {
			defer recuperar("delegado")
			if j := a.daWeb(web); j != nil {
				if j.tipo == "popup" {
					j.janela.Send(sel("close"))
				} else if j.tipo == "compras" {
					j.janela.Send(sel("orderOut:"), objc.ID(0))
				}
			}
		}},
		{Cmd: sel("webView:runJavaScriptAlertPanelWithMessage:initiatedByFrame:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, msg, _, bloco objc.ID) {
			defer recuperar("delegado")
			caixaAlerta(textoGo(msg), "OK")
			chamarBloco(bloco)
		}},
		{Cmd: sel("webView:runJavaScriptConfirmPanelWithMessage:initiatedByFrame:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, msg, _, bloco objc.ID) {
			defer recuperar("delegado")
			chamarBloco(bloco, simNao(caixaAlerta(textoGo(msg), "OK", "Cancelar") == 1000))
		}},
		{Cmd: sel("webView:runJavaScriptTextInputPanelWithPrompt:defaultText:initiatedByFrame:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, pergunta, padrao, _, bloco objc.ID) {
			defer recuperar("delegado")
			if t, ok := caixaTexto(textoGo(pergunta), textoGo(padrao)); ok {
				chamarBloco(bloco, uintptr(nsTexto(t)))
			} else {
				chamarBloco(bloco, 0)
			}
		}},
		{Cmd: sel("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _, params, _, bloco objc.ID) {
			defer recuperar("delegado")
			painel := classe("NSOpenPanel").Send(sel("openPanel"))
			painel.Send(sel("setCanChooseFiles:"), true)
			painel.Send(sel("setAllowsMultipleSelection:"), objc.Send[bool](params, sel("allowsMultipleSelection")))
			if responde(params, "allowsDirectories") {
				painel.Send(sel("setCanChooseDirectories:"), objc.Send[bool](params, sel("allowsDirectories")))
			}
			if objc.Send[int](painel, sel("runModal")) == 1 {
				chamarBloco(bloco, uintptr(painel.Send(sel("URLs"))))
			} else {
				chamarBloco(bloco, 0)
			}
		}},
		// Mensagens das páginas (função do robô e rede)
		{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: func(_ objc.ID, _ objc.SEL, _, msg objc.ID) {
			defer recuperar("delegado")
			j := a.daWeb(msg.Send(sel("webView")))
			if j == nil {
				return
			}
			if corpo := textoGo(msg.Send(sel("body"))); strings.Contains(corpo, `"tipo":"diagnostico"`) {
				go a.copiarDiagnostico("pedido na página de erro (" + j.tipo + ": " + semValores(j.url) + ")")
				return
			}
			select {
			case a.mensagens <- mensagemPagina{janela: j.id, texto: textoGo(msg.Send(sel("body")))}:
			default:
			}
		}},
		// Downloads
		{Cmd: sel("download:decideDestinationUsingResponse:suggestedFilename:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, download, _, nome, bloco objc.ID) {
			defer recuperar("delegado")
			home, _ := os.UserHomeDir()
			destino := nomeLivre(filepath.Join(home, "Downloads"), textoGo(nome))
			a.mu.Lock()
			a.downloads[download] = destino
			a.mu.Unlock()
			chamarBloco(bloco, uintptr(classe("NSURL").Send(sel("fileURLWithPath:"), nsTexto(destino))))
		}},
		{Cmd: sel("downloadDidFinish:"), Fn: func(_ objc.ID, _ objc.SEL, download objc.ID) {
			defer recuperar("delegado")
			a.mu.Lock()
			destino := a.downloads[download]
			delete(a.downloads, download)
			a.mu.Unlock()
			if destino == "" {
				return
			}
			registrarLog("arquivo baixado: %s", filepath.Base(destino))
			lista := classe("NSArray").Send(sel("arrayWithObject:"), classe("NSURL").Send(sel("fileURLWithPath:"), nsTexto(destino)))
			classe("NSWorkspace").Send(sel("sharedWorkspace")).Send(sel("activateFileViewerSelectingURLs:"), lista)
		}},
		{Cmd: sel("download:didFailWithError:resumeData:"), Fn: func(_ objc.ID, _ objc.SEL, download, erro, _ objc.ID) {
			defer recuperar("delegado")
			a.mu.Lock()
			delete(a.downloads, download)
			a.mu.Unlock()
			registrarLog("download falhou: %s", textoErroJS(erro))
			caixaAlerta("O arquivo não foi baixado: "+textoErroJS(erro), "OK")
		}},
	}
	var protocolos []*objc.Protocol
	for _, nome := range []string{"NSApplicationDelegate", "NSWindowDelegate", "WKNavigationDelegate", "WKUIDelegate", "WKScriptMessageHandler", "WKDownloadDelegate"} {
		if p := objc.GetProtocol(nome); p != nil {
			protocolos = append(protocolos, p)
		}
	}
	return objc.RegisterClass("MontzionDelegado", objc.GetClass("NSObject"), protocolos, nil, metodos)
}

// janelaNova: a página pediu uma janela nova (target=_blank, window.open).
func (a *appMac) janelaNova(web, conf, acao objc.ID) objc.ID {
	endereco := enderecoDe(acao.Send(sel("request")).Send(sel("URL")))
	j := a.daWeb(web)
	if j == nil {
		return 0
	}
	externo := strings.HasPrefix(endereco, "http://") || strings.HasPrefix(endereco, "https://")
	if j.tipo == "compras" {
		// Pop-ups do gov.br/Compras.gov.br abrem na própria janela do Compras (a sessão fica num lugar só); os avisos
		// do portal (/popup/popup.asp) são descartados.
		switch {
		case endereco == "" || strings.HasPrefix(endereco, "about:") || popupDeAviso.MatchString(endereco):
			registrarLog("janela do Compras: pop-up de aviso ignorado: %s", semValores(endereco))
		case ehGovBr(endereco, a.cfg):
			registrarLog("janela do Compras: pop-up aberto na mesma janela: %s", semValores(endereco))
			carregar(j.web, endereco)
		case externo:
			abrirNoNavegador(endereco)
		}
		return 0
	}
	if externo && !a.interno(endereco) {
		abrirNoNavegador(endereco) // PNCP, portais, WhatsApp...: navegador padrão
		return 0
	}
	// Página da plataforma, arquivo (blob:, data:) ou página em branco que o script vai preencher: janela do aplicativo.
	r := retangulo(0, 0, 1100, 800)
	w := a.novaJanelaCocoa(nomeApp, r)
	nova := a.novaWeb(conf, r)
	w.Send(sel("setContentView:"), nova)
	w.Send(sel("center"))
	a.registrar("popup", w, nova, conf.Send(sel("userContentController")), j.id)
	mostrarJanelaMac(w)
	return nova
}

func (a *appMac) falhouNavegacao(web, erro objc.ID) {
	codigo := objc.Send[int](erro, sel("code"))
	if codigo == -999 || codigo == 102 { // cancelada (outra navegação começou) / virou download
		return
	}
	j := a.daWeb(web)
	if j == nil {
		return
	}
	info := erro.Send(sel("userInfo"))
	destino := ""
	if info != 0 {
		destino = textoGo(info.Send(sel("objectForKey:"), nsTexto("NSErrorFailingURLStringKey")))
	}
	if destino == "" {
		destino = j.url
	}
	if destino == "" || strings.HasPrefix(destino, "about:") {
		destino = a.cfg.Plataforma
		if j.tipo == "compras" {
			destino = a.cfg.paginaLogin()
		}
	}
	a.mu.Lock()
	a.falhas[j.id]++
	n := a.falhas[j.id]
	a.mu.Unlock()
	motivo := textoGo(erro.Send(sel("localizedDescription")))
	site := destino
	if u, err := url.Parse(destino); err == nil && u.Host != "" {
		site = u.Host
	}
	motivo = fmt.Sprintf("%s (%s, erro %d)", motivo, site, codigo)
	registrarLog("janela do Mac (%s): página não carregou (tentativa %d): %s", j.tipo, n, motivo)
	if n > 30 {
		return // não fica tentando para sempre
	}
	web.Send(sel("loadHTMLString:baseURL:"), nsTexto(paginaSemConexao(destino, motivo)), objc.ID(0))
}

// copiarDiagnostico: o diagnóstico do Mac (sem senhas, tokens nem números de documentos) vai para a área de
// transferência e um aviso diz para colar na conversa com o suporte. Funciona mesmo sem a plataforma carregada.
func (a *appMac) copiarDiagnostico(motivo string) {
	diag := diagnosticoMac(motivo)
	_ = os.WriteFile(filepath.Join(pastaInstalacao(), "diagnostico-abertura.txt"), []byte(diag), 0o644)
	naPrincipal(func() {
		quadro := classe("NSPasteboard").Send(sel("generalPasteboard"))
		quadro.Send(sel("clearContents"))
		quadro.Send(sel("setString:forType:"), nsTexto(diag), nsTexto("public.utf8-plain-text"))
		caixaAlerta("Diagnóstico copiado.\n\nCole na conversa com o suporte (Cmd+V). Ele não tem senhas, tokens nem CPF/CNPJ.", "OK")
	})
}

// ---------- menus ----------

func itemDeMenu(menu objc.ID, titulo, acao, tecla string, alvo objc.ID) objc.ID {
	item := menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsTexto(titulo), sel(acao), nsTexto(tecla))
	if alvo != 0 {
		item.Send(sel("setTarget:"), alvo)
	}
	return item
}

func submenu(barra objc.ID, titulo string) objc.ID {
	item := classe("NSMenuItem").Send(sel("new"))
	menu := classe("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), nsTexto(titulo))
	item.Send(sel("setSubmenu:"), menu)
	barra.Send(sel("addItem:"), item)
	return menu
}

func (a *appMac) montarMenus(app objc.ID) {
	barra := classe("NSMenu").Send(sel("new"))
	m := submenu(barra, nomeApp)
	itemDeMenu(m, "Sobre o "+nomeApp, "orderFrontStandardAboutPanel:", "", 0)
	m.Send(sel("addItem:"), classe("NSMenuItem").Send(sel("separatorItem")))
	itemDeMenu(m, "Ocultar o "+nomeApp, "hide:", "h", 0)
	itemDeMenu(m, "Ocultar os outros", "hideOtherApplications:", "", 0)
	itemDeMenu(m, "Mostrar todos", "unhideAllApplications:", "", 0)
	m.Send(sel("addItem:"), classe("NSMenuItem").Send(sel("separatorItem")))
	itemDeMenu(m, "Sair do "+nomeApp, "terminate:", "q", 0)

	e := submenu(barra, "Editar")
	itemDeMenu(e, "Desfazer", "undo:", "z", 0)
	itemDeMenu(e, "Refazer", "redo:", "Z", 0)
	e.Send(sel("addItem:"), classe("NSMenuItem").Send(sel("separatorItem")))
	itemDeMenu(e, "Recortar", "cut:", "x", 0)
	itemDeMenu(e, "Copiar", "copy:", "c", 0)
	itemDeMenu(e, "Colar", "paste:", "v", 0)
	itemDeMenu(e, "Selecionar tudo", "selectAll:", "a", 0)

	v := submenu(barra, "Visualizar")
	itemDeMenu(v, "Recarregar a página", "recarregar:", "r", a.delegado)
	itemDeMenu(v, "Voltar", "goBack:", "[", 0)
	itemDeMenu(v, "Avançar", "goForward:", "]", 0)
	v.Send(sel("addItem:"), classe("NSMenuItem").Send(sel("separatorItem")))
	itemDeMenu(v, "Janela do gov.br (Compras.gov.br)", "mostrarCompras:", "", a.delegado)

	ajuda := submenu(barra, "Ajuda")
	itemDeMenu(ajuda, "Copiar diagnóstico para o suporte", "copiarDiagnostico:", "", a.delegado)
	j := submenu(barra, "Janela")
	itemDeMenu(j, "Minimizar", "performMiniaturize:", "m", 0)
	itemDeMenu(j, "Fechar", "performClose:", "w", 0)
	app.Send(sel("setMainMenu:"), barra)
	app.Send(sel("setWindowsMenu:"), j)
}

// ---------- abertura ----------

// aoAbrir: o sistema terminou de abrir o aplicativo: janela da plataforma, ponte do robô e pedidos de outra abertura.
func (a *appMac) aoAbrir() {
	app := classe("NSApplication").Send(sel("sharedApplication"))
	a.montarMenus(app)
	// O macOS não deixa o Montzion "dormir" (App Nap) quando a janela fica atrás: os lances não podem atrasar.
	a.atividade = classe("NSProcessInfo").Send(sel("processInfo")).Send(sel("beginActivityWithOptions:reason:"), uint64(0x00EFFFFF), nsTexto("Robô de lances do Montzion"))
	inicial := a.cfg.Plataforma
	if a.caminho != "" {
		inicial = endereco + a.caminho
	}
	a.abrirPlataforma(inicial)
	registrarLog("janela própria aberta (WebKit do Mac)")
	go func() {
		for range time.Tick(500 * time.Millisecond) {
			naPrincipal(a.verEnderecos)
		}
	}()
	go func() {
		for m := range a.mensagens {
			a.emu.Mensagem(m.janela, m.texto)
		}
	}()
	go func() {
		cliente := novoClienteCDP(a.emu)
		p := novaPonte(a.cfg, cliente)
		p.abrirCompras = a.abrirCompras
		p.esconderCompras = a.esconderCompras
		registrarLog("ponte do robô ligada (janelas do Mac)")
		if err := p.Rodar(); err != nil {
			registrarLog("ponte do robô parou: %v", err)
		}
	}()
	go limparModoNavegadorAntigo()
}

// marcaNativo: arquivo que existe enquanto a janela do Mac está aberta. Se na abertura seguinte ele ainda estiver lá,
// a anterior fechou sozinha (queda).
func marcaNativo() string { return filepath.Join(pastaInstalacao(), "janela-mac-aberta") }

// quedasRecentes conta as quedas da janela do Mac na última hora (e anota a de agora, se houve).
func quedasRecentes() int {
	arquivo := filepath.Join(pastaInstalacao(), "janela-mac-quedas")
	var lista []int64
	if dados, err := os.ReadFile(arquivo); err == nil {
		for _, c := range strings.Fields(string(dados)) {
			if t, err := strconv.ParseInt(c, 10, 64); err == nil && time.Since(time.Unix(t, 0)) < time.Hour {
				lista = append(lista, t)
			}
		}
	}
	if existe(marcaNativo()) {
		registrarLog("a janela do Mac fechou sozinha na última vez (queda)")
		lista = append(lista, time.Now().Unix())
		_ = os.Remove(marcaNativo())
	}
	partes := make([]string, len(lista))
	for i, t := range lista {
		partes[i] = strconv.FormatInt(t, 10)
	}
	_ = os.WriteFile(arquivo, []byte(strings.Join(partes, " ")), 0o644)
	return len(lista)
}

// errosMac: onde vão as mensagens de erro do processo (a do Go quando ele cai e as do sistema), para o diagnóstico.
func errosMac() string { return filepath.Join(pastaInstalacao(), "erros-mac.log") }

// guardarErrosDoProcesso manda a saída de erros do processo para errosMac (se o Montzion cair, o motivo fica lá).
func guardarErrosDoProcesso() {
	modo := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(errosMac()); err == nil && st.Size() > 2<<20 {
		modo = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(errosMac(), modo, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "\n=== Montzion %s aberto em %s ===\n", versao, time.Now().Format("02/01 15:04:05"))
	_ = syscall.Dup2(int(f.Fd()), 2)
	os.Stderr = f
}

var excecaoObjC uintptr

// registrarExcecoesObjC: erro do próprio Mac (exceção do Objective-C) que derrubaria o Montzion fica no registro, com o
// motivo e onde aconteceu.
func registrarExcecoesObjC() {
	lib, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return
	}
	var definir func(uintptr)
	purego.RegisterLibFunc(&definir, lib, "NSSetUncaughtExceptionHandler")
	excecaoObjC = purego.NewCallback(func(exc uintptr) uintptr {
		e := objc.ID(exc)
		pilha := textoGo(e.Send(sel("callStackSymbols")))
		if len(pilha) > 3000 {
			pilha = pilha[:3000]
		}
		registrarLog("janela do Mac: erro do sistema %s: %s | %s", textoGo(e.Send(sel("name"))), textoGo(e.Send(sel("reason"))), strings.ReplaceAll(pilha, "\n", " / "))
		return 0
	})
	definir(excecaoObjC)
}

// avisarQueda: o Montzion fechou sozinho da última vez. Uma caixa do Mac (antes da janela) oferece copiar o
// diagnóstico, que traz o motivo técnico da queda.
func avisarQueda(n int) {
	vezes := "da última vez"
	if n > 1 {
		vezes = fmt.Sprintf("%d vezes na última hora", n)
	}
	if dialogo("O Montzion fechou sozinho "+vezes+".\n\nCopie o diagnóstico e mande para o suporte: ele mostra o motivo (sem senhas, tokens nem CPF/CNPJ). O Montzion vai abrir de novo.", "", "Abrir sem copiar", "Copiar diagnóstico") != "Copiar diagnóstico" {
		return
	}
	diag := diagnosticoMac(fmt.Sprintf("o Montzion fechou sozinho (%d vez(es) na última hora)", n))
	copiar := exec.Command("/usr/bin/pbcopy")
	copiar.Stdin = strings.NewReader(diag)
	_ = copiar.Run()
	_ = os.WriteFile(filepath.Join(pastaInstalacao(), "diagnostico-abertura.txt"), []byte(diag), 0o644)
	dialogo("Diagnóstico copiado. Cole na conversa com o suporte (Cmd+V).", "", "OK")
}

// rodarNativo abre o Montzion com as janelas do Mac. Volta com erro antes de abrir se o macOS não tiver o necessário
// (aí o Montzion segue pelo modo antigo, com o Chrome).
func rodarNativo(caminho string, trava net.Listener) error {
	if maior, _ := versaoMacOS(); maior > 0 && maior < 11 {
		return fmt.Errorf("macOS %d: a janela própria pede o macOS 11 ou mais novo", maior)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/Cocoa.framework/Cocoa", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return fmt.Errorf("Cocoa: %w", err)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/WebKit.framework/WebKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return fmt.Errorf("WebKit: %w", err)
	}
	if !objc.Send[bool](classe("WKWebView"), sel("instancesRespondToSelector:"), sel("callAsyncJavaScript:arguments:inFrame:inContentWorld:completionHandler:")) {
		return errors.New("o WebKit deste Mac é antigo (precisa do macOS 11)")
	}
	if n := quedasRecentes(); n > 0 {
		// Fechou sozinho da última vez: oferece o diagnóstico (com o motivo técnico da queda) antes de abrir de novo.
		// Continua com a janela do Mac (não volta para o navegador).
		avisarQueda(n)
	}
	guardarErrosDoProcesso()
	registrarExcecoesObjC()
	if err := prepararFilaPrincipal(); err != nil {
		return fmt.Errorf("fila principal: %w", err)
	}
	a := &appMac{cfg: configuracao(), caminho: caminho, janelas: map[string]*janelaMac{}, downloads: map[objc.ID]string{},
		mensagens: make(chan mensagemPagina, 4096), falhas: map[string]int{}}
	a.baixarOK = objc.Send[bool](classe("WKNavigationAction"), sel("instancesRespondToSelector:"), sel("shouldPerformDownload"))
	a.emu = novoEmuladorCDP(a)
	classeDelegado, err := a.registrarClasse()
	if err != nil {
		return fmt.Errorf("delegado: %w", err)
	}
	a.delegado = objc.ID(classeDelegado).Send(sel("new"))
	a.pool = classe("WKProcessPool").Send(sel("new"))
	appNativo = a
	reiniciarAplicativo = func() { a.Sair() }
	if trava != nil {
		go a.atender(trava)
	}
	_ = os.WriteFile(marcaNativo(), []byte(strconv.Itoa(os.Getpid())), 0o644)
	app := classe("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("setActivationPolicy:"), 0) // aplicativo comum: ícone no Dock e menus
	app.Send(sel("setDelegate:"), a.delegado)
	app.Send(sel("activateIgnoringOtherApps:"), true)
	app.Send(sel("run"))
	return nil
}

// atender: pedidos de uma segunda abertura (trazer para a frente, abrir uma página, fechar para atualizar).
func (a *appMac) atender(trava net.Listener) {
	for {
		c, err := trava.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			buf := make([]byte, 4096)
			n, _ := c.Read(buf)
			linha := string(buf[:n])
			switch {
			case linha == pedidoFechar:
				registrarLog("pedido para fechar (atualização)")
				_, _ = c.Write([]byte("ok\n"))
				a.Sair()
			case linha == pedidoFocar:
				naPrincipal(func() {
					if j := a.doTipo("plataforma"); j != nil {
						mostrarJanelaMac(j.janela)
					}
				})
				_, _ = c.Write([]byte(respostaFocar(true)))
			default:
				if caminho := lerPedidoAbrir(linha); caminho != "" {
					naPrincipal(func() {
						if j := a.doTipo("plataforma"); j != nil {
							carregar(j.web, endereco+caminho)
							mostrarJanelaMac(j.janela)
						}
					})
					_, _ = c.Write([]byte(respostaFocar(true)))
				}
			}
		}(c)
	}
}

// limparModoNavegadorAntigo: com a janela do Mac funcionando, o Chrome do modo antigo não é mais usado. Fecha o que
// tiver ficado aberto dele e, depois de uns minutos com a janela própria funcionando, apaga o navegador baixado
// (~200 MB), os perfis antigos e os atalhos do site criados dentro dele.
func limparModoNavegadorAntigo() {
	// Download do navegador do modo antigo que tenha começado (não é mais usado).
	_ = exec.Command("/usr/bin/pkill", "-f", "MacOS/montzion --preparar-navegador").Run()
	encerrarNavegadorDoPerfil(filepath.Join(pastaInstalacao(), "PerfilMontzion"))
	encerrarNavegadorDoPerfil(filepath.Join(pastaInstalacao(), "Navegador"))
	time.Sleep(3 * time.Minute)
	apagarAtalhosDoNavegador()
	for _, p := range []string{pastaNavegadorProprio(), filepath.Join(pastaInstalacao(), "PerfilMontzion"), filepath.Join(pastaInstalacao(), "Navegador")} {
		if existe(p) {
			if err := os.RemoveAll(p); err == nil {
				registrarLog("modo antigo (Chrome) apagado: %s", filepath.Base(p))
			}
		}
	}
}
