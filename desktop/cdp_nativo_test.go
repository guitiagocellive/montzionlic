package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// motorFalso: janelas nativas de mentira, que anotam o que a ponte pediu.
type motorFalso struct {
	mu        sync.Mutex
	janelas   []janelaWebInfo
	scripts   map[string][]string
	avaliados map[string][]string
	navegou   map[string]string
	valores   func(id, expressao string) (json.RawMessage, string)
}

func (f *motorFalso) Janelas() []janelaWebInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]janelaWebInfo{}, f.janelas...)
}
func (f *motorFalso) Navegar(id, endereco string) error {
	f.mu.Lock()
	f.navegou[id] = endereco
	f.mu.Unlock()
	return nil
}
func (f *motorFalso) Recarregar(string) error { return nil }
func (f *motorFalso) Avaliar(id, expressao string, aguardar bool, espera time.Duration) (json.RawMessage, string, error) {
	f.mu.Lock()
	f.avaliados[id] = append(f.avaliados[id], expressao)
	val := f.valores
	f.mu.Unlock()
	if val != nil {
		v, exc := val(id, expressao)
		return v, exc, nil
	}
	return json.RawMessage(`null`), "", nil
}
func (f *motorFalso) ScriptNovo(id, fonte string) error {
	f.mu.Lock()
	f.scripts[id] = append(f.scripts[id], fonte)
	f.mu.Unlock()
	return nil
}
func (f *motorFalso) LimparCache() error                 { return nil }
func (f *motorFalso) Ativar(string) error                { return nil }
func (f *motorFalso) Fechar(string) error                { return nil }
func (f *motorFalso) CriarJanela(string) (string, error) { return "9", nil }
func (f *motorFalso) Sair()                              {}

func (f *motorFalso) temScript(id, trecho string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.scripts[id] {
		if strings.Contains(s, trecho) {
			return true
		}
	}
	return false
}

func (f *motorFalso) avaliou(id, trecho string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.avaliados[id] {
		if strings.Contains(s, trecho) {
			return true
		}
	}
	return false
}

func esperarAte(t *testing.T, oque string, cond func() bool) {
	t.Helper()
	limite := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(limite) {
			t.Fatalf("não aconteceu: %s", oque)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A ponte do robô, sem mudar nada, funciona sobre janelas nativas (Mac/WebKit) pelo emulador do protocolo: liga a
// função da página, responde à página, vê a rede da sala de disputa (versão do sistema e lista de disputas) e
// acompanha as janelas.
func TestPonteSobreJanelasNativas(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	defer func() {
		motorDoAppMu.Lock()
		motorDoApp = nil
		motorDoAppMu.Unlock()
	}()
	cfg := configPonte{Plataforma: "https://plataforma.teste", Compras: "https://compras.teste"}
	f := &motorFalso{scripts: map[string][]string{}, avaliados: map[string][]string{}, navegou: map[string]string{},
		janelas: []janelaWebInfo{{ID: "1", URL: "https://plataforma.teste/disputas"}}}
	e := novoEmuladorCDP(f)
	cli := novoClienteCDP(e)
	p := novaPonte(cfg, cli)
	erro := make(chan error, 1)
	go func() { erro <- p.Rodar() }()

	// A plataforma ganha a função do robô (no começo de cada página e na página atual).
	esperarAte(t, "função do robô na plataforma", func() bool { return f.temScript("1", `"montzionRobo"`) && f.avaliou("1", `"montzionRobo"`) })

	// A página chama a função: a ponte atende e responde na própria página.
	e.Mensagem("1", `{"tipo":"funcao","nome":"montzionRobo","payload":"{\"id\":7,\"tipo\":\"atualizar\"}"}`)
	esperarAte(t, "resposta à página", func() bool { return f.avaliou("1", "__montzionRoboResposta(7,") })

	// Abre a janela do Compras.gov.br: a ponte liga a rede dela.
	f.mu.Lock()
	f.janelas = append(f.janelas, janelaWebInfo{ID: "2", URL: "https://compras.teste/comprasnet-web/seguro/fornecedor/disputa"})
	f.mu.Unlock()
	e.JanelaCriada(janelaWebInfo{ID: "2", URL: "https://compras.teste/comprasnet-web/seguro/fornecedor/disputa"})
	esperarAte(t, "rede ligada na janela do Compras", func() bool { return f.temScript("2", "__montzionRede") })

	// Pedido da sala com a versão do sistema nos cabeçalhos (o fetch manda os nomes em minúsculas).
	e.Mensagem("2", `{"tipo":"rede","fase":"pedido","id":"a1","url":"https://compras.teste/comprasnet-disputa/v1/x","cabecalhos":{"x-version-number":"9.9.9","x-device-platform":"WEB"}}`)
	esperarAte(t, "versão do sistema lida", func() bool {
		p.motor.mu.Lock()
		defer p.motor.mu.Unlock()
		return p.motor.versaoSistema == "9.9.9"
	})

	// Resposta da lista de disputas: a ponte guarda o corpo.
	e.Mensagem("2", `{"tipo":"rede","fase":"resposta","id":"a2","url":"https://compras.teste/comprasnet-fase-externa/v1/compras/em-disputa?x=1","status":200,"corpo":"[{\"compra\":1}]"}`)
	esperarAte(t, "lista de disputas guardada", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return string(p.lista) == `[{"compra":1}]`
	})

	// A janela muda de endereço e depois fecha.
	e.JanelaMudou(janelaWebInfo{ID: "2", URL: "https://compras.teste/comprasnet-web/seguro/fornecedor/compras"})
	esperarAte(t, "endereço novo", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		a := p.alvos["2"]
		return a != nil && strings.HasSuffix(a.url, "/compras")
	})
	e.JanelaFechada("2")
	esperarAte(t, "janela fechada", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.alvos["2"] == nil
	})

	// Avaliação com valor e com exceção da página.
	f.mu.Lock()
	f.valores = func(id, expressao string) (json.RawMessage, string) {
		if strings.Contains(expressao, "falha") {
			return nil, "ReferenceError: falha"
		}
		return json.RawMessage(`"ok"`), ""
	}
	f.mu.Unlock()
	if s, err := p.avaliar(sessaoDaJanela("1"), `"ok"`, time.Second); err != nil || s != "ok" {
		t.Fatalf("avaliar: %q %v", s, err)
	}
	if _, err := p.avaliar(sessaoDaJanela("1"), `falha()`, time.Second); err == nil || !strings.Contains(err.Error(), "ReferenceError") {
		t.Fatalf("exceção da página: %v", err)
	}

	e.Fechar()
	select {
	case <-erro:
	case <-time.After(5 * time.Second):
		t.Fatal("a ponte não parou quando o aplicativo fechou")
	}
}
