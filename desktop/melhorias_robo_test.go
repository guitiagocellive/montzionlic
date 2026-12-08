package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Disputa de 08/12: o lance de R$ 662,98 foi aceito e, 3 ms depois, uma leitura com o valor de antes fez o robô
// mandar o mesmo valor de novo (recusado). Nos 10 s depois do aceite, o nosso lance é no máximo o valor aceito.
func TestLanceAceitoValeMaisQueLeituraVelha(t *testing.T) {
	agora := time.Now()
	velho := 680.0
	e := estadoItem{Nosso: &velho}
	usarLanceAceito(&e, valorEnviado{662.98, agora.Add(-time.Second)}, agora)
	if e.Nosso == nil || *e.Nosso != 662.98 {
		t.Fatalf("nosso = %v, queria 662,98", e.Nosso)
	}
	// Leitura mais nova e mais baixa (outro lance nosso depois): fica a leitura.
	novo := 650.0
	e = estadoItem{Nosso: &novo}
	usarLanceAceito(&e, valorEnviado{662.98, agora.Add(-time.Second)}, agora)
	if *e.Nosso != 650 {
		t.Fatalf("nosso = %v, queria 650", *e.Nosso)
	}
	// Passados 10 s, vale o que o Compras.gov.br diz (ex.: o pregoeiro excluiu o lance).
	e = estadoItem{Nosso: &velho}
	usarLanceAceito(&e, valorEnviado{662.98, agora.Add(-11 * time.Second)}, agora)
	if *e.Nosso != 680 {
		t.Fatalf("nosso = %v, queria 680 (aceite antigo não vale mais)", *e.Nosso)
	}
}

func TestEstoqueCaptchas(t *testing.T) {
	casos := []struct {
		perto int
		final bool
		quer  int
	}{{0, false, 2}, {1, false, 2}, {1, true, 3}, {4, true, 5}, {4, false, 5}, {9, true, 6}}
	for _, c := range casos {
		if got := estoqueCaptchas(c.perto, c.final); got != c.quer {
			t.Errorf("estoqueCaptchas(%d, %v) = %d, queria %d", c.perto, c.final, got, c.quer)
		}
	}
}

// A ligação com o navegador caiu e voltou (Mac, 08/12 13:18 e 13:26): a ponte nova continua com o mesmo motor, em vez
// de criar outro e deixar o antigo rodando com a configuração velha.
func TestPonteReligadaUsaOMesmoMotor(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	motorDoAppMu.Lock()
	motorDoApp = nil
	motorDoAppMu.Unlock()
	defer func() {
		motorDoAppMu.Lock()
		motorDoApp = nil
		motorDoAppMu.Unlock()
	}()
	cfg := configPonte{Plataforma: "http://plataforma", Compras: "http://compras"}
	p1 := novaPonte(cfg, nil)
	p2 := novaPonte(cfg, nil)
	if p1.motor != p2.motor {
		t.Fatal("a ponte religada criou outro motor")
	}
	if p2.motor.pt() != p2 {
		t.Fatal("o motor não passou a usar a ponte nova")
	}
	// Religada há pouco: as janelas ainda não foram reencontradas, mas a sessão continua.
	p2.motor.mu.Lock()
	p2.motor.token = "token"
	p2.motor.mu.Unlock()
	p2.motor.verSessao()
	p2.motor.mu.Lock()
	tok := p2.motor.token
	p2.motor.mu.Unlock()
	if tok != "token" {
		t.Fatal("a sessão foi dada como perdida logo depois de religar")
	}
}

// Lance sem resposta: desiste em ~3 s e não reenvia pela janela (o Compras.gov.br pode ter recebido).
func TestLanceSemRespostaNaoReenvia(t *testing.T) {
	var lances atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/lances") {
			lances.Add(1)
			time.Sleep(5 * time.Second)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	apiSemPrefixo.Store(false)
	m := &motor{token: "x", httpc: srv.Client()}
	m.pAtual.Store(&ponte{cfg: configPonte{Compras: srv.URL}}) // sem navegador: reenviar pela janela daria pânico
	inicio := time.Now()
	_, _, err := m.pedir("POST", "/comprasnet-disputa/v1/compras/1/itens/1/lances", map[string]any{"valorInformado": 1})
	if err == nil {
		t.Fatal("queria erro de tempo esgotado")
	}
	if d := time.Since(inicio); d > 4*time.Second {
		t.Fatalf("esperou %v (queria ~3 s)", d)
	}
	if n := lances.Load(); n != 1 {
		t.Fatalf("o lance foi enviado %d vezes", n)
	}
	// Leitura (não lance) continua com o tempo normal e sem mudança.
	if !time.Now().Before(m.diretoAte) {
		t.Fatal("depois da falha, os próximos pedidos deviam ir pela janela por 5 min")
	}
}
