package main

// Emulador do protocolo do DevTools sobre janelas nativas. No Mac o Montzion usa o WebKit do próprio sistema (o motor
// do Safari), que não tem porta de controle como o WebView2 do Windows. Para a ponte e o robô continuarem iguais nos
// dois sistemas, este emulador atende os comandos do protocolo que a ponte usa (janelas, scripts, avaliação,
// funções da página e rede) com as janelas nativas do aplicativo (motorWeb) e gera os mesmos eventos.
//
// A rede é vista por um script posto nas páginas (fetch e XMLHttpRequest): a ponte só precisa dos cabeçalhos dos
// pedidos da sala de disputa (versão do sistema) e do corpo da lista de disputas.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/textproto"
	"strings"
	"sync"
	"time"
)

// janelaWebInfo: uma janela (página) do aplicativo.
type janelaWebInfo struct {
	ID      string
	URL     string
	Abridor string // janela que abriu esta (pop-up), se houver
}

// motorWeb: o que as janelas nativas sabem fazer (implementado em webkit_darwin.go; nos testes, por um falso).
type motorWeb interface {
	Janelas() []janelaWebInfo
	Navegar(id, endereco string) error
	Recarregar(id string) error
	// Avaliar roda a expressão na página (esperando a promessa, se aguardar) e devolve o valor em JSON, ou o texto
	// da exceção da página.
	Avaliar(id, expressao string, aguardar bool, espera time.Duration) (valor json.RawMessage, excecao string, err error)
	ScriptNovo(id, fonte string) error // roda no começo de cada página nova (e em todos os quadros)
	LimparCache() error
	Ativar(id string) error
	Fechar(id string) error
	CriarJanela(endereco string) (string, error)
	Sair()
}

// Mensagens das páginas para o aplicativo: window.webkit.messageHandlers.montzion.postMessage(JSON).
const nomeCanalNativo = "montzion"

// scriptFuncaoNativa: a função que a página chama (como o Runtime.addBinding do protocolo).
func scriptFuncaoNativa(nome string) string {
	return fmt.Sprintf(`(() => {
  const nome = %s;
  if (window[nome] && window[nome].__montzion) return;
  const f = function (payload) {
    try { window.webkit.messageHandlers.%s.postMessage(JSON.stringify({ tipo: "funcao", nome, payload: String(payload) })); } catch (e) {}
  };
  f.__montzion = true;
  window[nome] = f;
})();`, jsTexto(nome), nomeCanalNativo)
}

// scriptRedeNativa: avisa o aplicativo dos pedidos (cabeçalhos) e das respostas (situação; o corpo só da lista de
// disputas, a mesma rota que a ponte guarda em rotaLista) feitos pela página por fetch e XMLHttpRequest.
var scriptRedeNativa = `(() => {
  if (window.__montzionRede) return;
  window.__montzionRede = true;
  const canal = () => { try { return window.webkit.messageHandlers.` + nomeCanalNativo + `; } catch (e) { return null; } };
  const enviar = (m) => { const c = canal(); if (c) { try { m.tipo = "rede"; c.postMessage(JSON.stringify(m)); } catch (e) {} } };
  const guardar = (u) => /\/comprasnet-fase-externa(?:\/api)?\/v1\/compras\/(em-disputa|participacoes)(\?|$)/.test(String(u || "").replace(/^https?:\/\/[^/]+/, ""));
  const absoluto = (u) => { try { return new URL(String(u), location.href).href; } catch (e) { return String(u || ""); } };
  let seq = 0;
  const novoId = () => (++seq) + "-" + Date.now();
  const fetchOriginal = window.fetch;
  if (fetchOriginal) {
    window.fetch = function (entrada, opcoes) {
      const id = novoId();
      const url = absoluto(typeof entrada === "string" || entrada instanceof URL ? entrada : (entrada && entrada.url));
      const cabecalhos = {};
      try { new Headers((opcoes && opcoes.headers) || (entrada && entrada.headers) || {}).forEach((v, k) => { cabecalhos[k] = v; }); } catch (e) {}
      enviar({ fase: "pedido", id, url, cabecalhos });
      return fetchOriginal.apply(this, arguments).then((r) => {
        try {
          if (guardar(r.url || url)) r.clone().text().then((t) => enviar({ fase: "resposta", id, url: r.url || url, status: r.status, corpo: t })).catch(() => {});
          else enviar({ fase: "resposta", id, url: r.url || url, status: r.status });
        } catch (e) {}
        return r;
      });
    };
  }
  const abrir = XMLHttpRequest.prototype.open, mandar = XMLHttpRequest.prototype.send, cabecalho = XMLHttpRequest.prototype.setRequestHeader;
  XMLHttpRequest.prototype.open = function (metodo, u) {
    this.__montzion = { id: novoId(), url: absoluto(u), cabecalhos: {} };
    return abrir.apply(this, arguments);
  };
  XMLHttpRequest.prototype.setRequestHeader = function (k, v) {
    if (this.__montzion) this.__montzion.cabecalhos[k] = v;
    return cabecalho.apply(this, arguments);
  };
  XMLHttpRequest.prototype.send = function () {
    const m = this.__montzion;
    if (m) {
      enviar({ fase: "pedido", id: m.id, url: m.url, cabecalhos: m.cabecalhos });
      this.addEventListener("loadend", () => {
        const url = this.responseURL || m.url;
        let corpo;
        if (guardar(url)) {
          try {
            if (this.responseType === "" || this.responseType === "text") corpo = this.responseText;
            else if (this.responseType === "json") corpo = JSON.stringify(this.response);
          } catch (e) {}
        }
        enviar({ fase: "resposta", id: m.id, url, status: this.status, corpo });
      });
    }
    return mandar.apply(this, arguments);
  };
})();`

type emuladorCDP struct {
	m       motorWeb
	saida   chan []byte
	fechado chan struct{}
	fechou  sync.Once

	mu         sync.Mutex
	descobrir  bool
	rede       map[string]bool     // janela -> Network.enable
	funcoes    map[string][]string // janela -> funções ligadas (Runtime.addBinding)
	corpos     map[string]string   // requestId -> corpo da resposta (só os guardados)
	ordem      []string
	naoAtende  map[string]bool // métodos que o emulador não conhece (registrados uma vez)
	conhecidas map[string]bool // janelas já anunciadas
}

func novoEmuladorCDP(m motorWeb) *emuladorCDP {
	return &emuladorCDP{m: m, saida: make(chan []byte, 4096), fechado: make(chan struct{}), rede: map[string]bool{},
		funcoes: map[string][]string{}, corpos: map[string]string{}, naoAtende: map[string]bool{}, conhecidas: map[string]bool{}}
}

func sessaoDaJanela(id string) string { return "S" + id }
func janelaDaSessao(s string) string  { return strings.TrimPrefix(s, "S") }

func (e *emuladorCDP) Enviar(dados []byte) error {
	select {
	case <-e.fechado:
		return errors.New("aplicativo fechado")
	default:
	}
	var m struct {
		ID        int64           `json:"id"`
		Method    string          `json:"method"`
		Params    json.RawMessage `json:"params"`
		SessionID string          `json:"sessionId"`
	}
	if err := json.Unmarshal(dados, &m); err != nil {
		return err
	}
	go e.atender(m.ID, m.Method, m.Params, m.SessionID)
	return nil
}

func (e *emuladorCDP) Receber() ([]byte, error) {
	select {
	case b := <-e.saida:
		return b, nil
	case <-e.fechado:
		return nil, errors.New("aplicativo fechado")
	}
}

func (e *emuladorCDP) Fechar() { e.fechou.Do(func() { close(e.fechado) }) }

func (e *emuladorCDP) mandar(v any) {
	dados, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case e.saida <- dados:
	case <-e.fechado:
	default: // fila cheia: descarta (como o cliente faz com eventos antigos de rede)
	}
}

func (e *emuladorCDP) evento(metodo, sessao string, params any) {
	m := map[string]any{"method": metodo, "params": params}
	if sessao != "" {
		m["sessionId"] = sessao
	}
	e.mandar(m)
}

func infoDe(j janelaWebInfo) map[string]any {
	i := map[string]any{"targetId": j.ID, "type": "page", "url": j.URL, "title": "", "attached": false}
	if j.Abridor != "" {
		i["openerId"] = j.Abridor
	}
	return i
}

func (e *emuladorCDP) atender(id int64, metodo string, params json.RawMessage, sessao string) {
	resultado, err := e.executar(metodo, params, janelaDaSessao(sessao))
	resposta := map[string]any{"id": id}
	if sessao != "" {
		resposta["sessionId"] = sessao
	}
	if err != nil {
		resposta["error"] = map[string]any{"code": -32000, "message": err.Error()}
	} else {
		if resultado == nil {
			resultado = map[string]any{}
		}
		resposta["result"] = resultado
	}
	e.mandar(resposta)
}

func (e *emuladorCDP) executar(metodo string, params json.RawMessage, janela string) (any, error) {
	var p map[string]any
	_ = json.Unmarshal(params, &p)
	texto := func(k string) string { s, _ := p[k].(string); return s }
	alvo := texto("targetId")
	switch metodo {
	case "Target.setDiscoverTargets":
		e.mu.Lock()
		e.descobrir = true
		e.mu.Unlock()
		for _, j := range e.m.Janelas() {
			e.JanelaCriada(j)
		}
		return nil, nil
	case "Target.getTargets":
		lista := []any{}
		for _, j := range e.m.Janelas() {
			lista = append(lista, infoDe(j))
		}
		return map[string]any{"targetInfos": lista}, nil
	case "Target.attachToTarget":
		if !e.existe(alvo) {
			return nil, fmt.Errorf("No target with given id found")
		}
		return map[string]any{"sessionId": sessaoDaJanela(alvo)}, nil
	case "Target.detachFromTarget", "Page.enable", "Runtime.enable", "Page.setLifecycleEventsEnabled", "Browser.setWindowBounds":
		return nil, nil
	case "Target.activateTarget":
		return nil, e.m.Ativar(alvo)
	case "Target.closeTarget":
		return map[string]any{"success": e.m.Fechar(alvo) == nil}, nil
	case "Target.createTarget":
		novo, err := e.m.CriarJanela(texto("url"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"targetId": novo}, nil
	case "Browser.getWindowForTarget":
		return map[string]any{"windowId": 1}, nil
	case "Browser.close":
		go e.m.Sair()
		return nil, nil
	case "Page.addScriptToEvaluateOnNewDocument":
		if err := e.m.ScriptNovo(janela, texto("source")); err != nil {
			return nil, err
		}
		return map[string]any{"identifier": "1"}, nil
	case "Page.navigate":
		if err := e.m.Navegar(janela, texto("url")); err != nil {
			return map[string]any{"frameId": janela, "errorText": err.Error()}, nil
		}
		return map[string]any{"frameId": janela}, nil
	case "Page.reload":
		return nil, e.m.Recarregar(janela)
	case "Runtime.evaluate":
		aguardar, _ := p["awaitPromise"].(bool)
		valor, excecao, err := e.m.Avaliar(janela, texto("expression"), aguardar, 60*time.Second)
		if err != nil {
			return nil, err
		}
		if excecao != "" {
			return map[string]any{"result": map[string]any{"type": "object", "subtype": "error"}, "exceptionDetails": map[string]any{"text": excecao}}, nil
		}
		var v any
		if len(valor) > 0 {
			_ = json.Unmarshal(valor, &v)
		}
		return map[string]any{"result": map[string]any{"type": tipoJS(v), "value": v}}, nil
	case "Runtime.addBinding":
		nome := texto("name")
		e.mu.Lock()
		e.funcoes[janela] = append(e.funcoes[janela], nome)
		e.mu.Unlock()
		script := scriptFuncaoNativa(nome)
		if err := e.m.ScriptNovo(janela, script); err != nil {
			return nil, err
		}
		_, _, _ = e.m.Avaliar(janela, script, false, 10*time.Second) // a página atual também ganha a função
		return nil, nil
	case "Network.enable":
		e.mu.Lock()
		ja := e.rede[janela]
		e.rede[janela] = true
		e.mu.Unlock()
		if !ja {
			if err := e.m.ScriptNovo(janela, scriptRedeNativa); err != nil {
				return nil, err
			}
			_, _, _ = e.m.Avaliar(janela, scriptRedeNativa, false, 10*time.Second)
		}
		return nil, nil
	case "Network.getResponseBody":
		e.mu.Lock()
		corpo, ok := e.corpos[texto("requestId")]
		e.mu.Unlock()
		if !ok {
			return nil, fmt.Errorf("No resource with given identifier found")
		}
		return map[string]any{"body": corpo, "base64Encoded": false}, nil
	case "Network.clearBrowserCache":
		return nil, e.m.LimparCache()
	}
	e.mu.Lock()
	novo := !e.naoAtende[metodo]
	e.naoAtende[metodo] = true
	e.mu.Unlock()
	if novo {
		registrarLog("janela do Mac: comando %s não existe no WebKit; ignorado", metodo)
	}
	return nil, fmt.Errorf("'%s' wasn't found", metodo)
}

func tipoJS(v any) string {
	switch v.(type) {
	case nil:
		return "undefined"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	}
	return "object"
}

func (e *emuladorCDP) existe(id string) bool {
	for _, j := range e.m.Janelas() {
		if j.ID == id {
			return true
		}
	}
	return false
}

// ---------- avisos das janelas nativas (chamados pelo motorWeb; não bloqueiam) ----------

func (e *emuladorCDP) JanelaCriada(j janelaWebInfo) {
	e.mu.Lock()
	anunciar := e.descobrir
	if anunciar {
		e.conhecidas[j.ID] = true
	}
	e.mu.Unlock()
	if anunciar {
		e.evento("Target.targetCreated", "", map[string]any{"targetInfo": infoDe(j)})
	}
}

func (e *emuladorCDP) JanelaMudou(j janelaWebInfo) {
	e.mu.Lock()
	anunciar, conhecida := e.descobrir, e.conhecidas[j.ID]
	e.conhecidas[j.ID] = true
	e.mu.Unlock()
	if !anunciar {
		return
	}
	metodo := "Target.targetInfoChanged"
	if !conhecida {
		metodo = "Target.targetCreated"
	}
	e.evento(metodo, "", map[string]any{"targetInfo": infoDe(j)})
}

func (e *emuladorCDP) JanelaFechada(id string) {
	e.mu.Lock()
	delete(e.conhecidas, id)
	delete(e.rede, id)
	delete(e.funcoes, id)
	e.mu.Unlock()
	e.evento("Target.detachedFromTarget", "", map[string]any{"sessionId": sessaoDaJanela(id), "targetId": id})
	e.evento("Target.targetDestroyed", "", map[string]any{"targetId": id})
}

// Mensagem: o que a página mandou pelo canal nativo (função da página ou aviso de rede).
func (e *emuladorCDP) Mensagem(janela, corpo string) {
	var m struct {
		Tipo       string            `json:"tipo"`
		Nome       string            `json:"nome"`
		Payload    string            `json:"payload"`
		Fase       string            `json:"fase"`
		ID         string            `json:"id"`
		URL        string            `json:"url"`
		Cabecalhos map[string]string `json:"cabecalhos"`
		Status     int               `json:"status"`
		Corpo      *string           `json:"corpo"`
	}
	if json.Unmarshal([]byte(corpo), &m) != nil {
		return
	}
	sessao := sessaoDaJanela(janela)
	switch m.Tipo {
	case "funcao":
		e.evento("Runtime.bindingCalled", sessao, map[string]any{"name": m.Nome, "payload": m.Payload, "executionContextId": 1})
	case "rede":
		e.mu.Lock()
		ligada := e.rede[janela]
		e.mu.Unlock()
		if !ligada {
			return
		}
		pedido := janela + ":" + m.ID
		switch m.Fase {
		case "pedido":
			cab := map[string]any{}
			for k, v := range m.Cabecalhos {
				cab[textproto.CanonicalMIMEHeaderKey(k)] = v
			}
			e.evento("Network.requestWillBeSent", sessao, map[string]any{"requestId": pedido, "request": map[string]any{"url": m.URL, "headers": cab}})
		case "resposta":
			if m.Corpo != nil {
				e.mu.Lock()
				e.corpos[pedido] = *m.Corpo
				e.ordem = append(e.ordem, pedido)
				for len(e.ordem) > 20 {
					delete(e.corpos, e.ordem[0])
					e.ordem = e.ordem[1:]
				}
				e.mu.Unlock()
			}
			e.evento("Network.responseReceived", sessao, map[string]any{"requestId": pedido, "response": map[string]any{"url": m.URL, "status": m.Status}})
			e.evento("Network.loadingFinished", sessao, map[string]any{"requestId": pedido})
		}
	}
}
