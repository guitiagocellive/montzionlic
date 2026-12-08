package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCaminhoAPI(t *testing.T) {
	apiSemPrefixo.Store(false)
	casos := map[string]string{
		"/comprasnet-fase-externa/v1/compras/em-disputa":                      "/comprasnet-fase-externa/api/v1/compras/em-disputa",
		"/comprasnet-disputa/v1/compras/1/itens/2/lances":                     "/comprasnet-disputa/api/v1/compras/1/itens/2/lances",
		"/comprasnet-mensagem/v2/chat/123?legadoAsp=false":                    "/comprasnet-mensagem/api/v2/chat/123?legadoAsp=false",
		"/comprasnet-usuario/v2/sessao/fornecedor/retoken":                    "/comprasnet-usuario/api/v2/sessao/fornecedor/retoken",
		"/comprasnet-fase-externa/public/v1/compras/1/itens/1/propostas":      "/comprasnet-fase-externa/api/public/v1/compras/1/itens/1/propostas",
		"/comprasnet-fase-externa/api/v1/compras/em-disputa":                  "/comprasnet-fase-externa/api/v1/compras/em-disputa", // já na forma nova
		"/comprasnet-web/seguro/fornecedor/disputa":                           "/comprasnet-web/seguro/fornecedor/disputa",          // página, não API
		"/comprasnet-websocket/socket/websocket":                              "/comprasnet-websocket/socket/websocket",
		`fetch("/comprasnet-fase-externa/v1/compras/" + e + "/participacao")`: `fetch("/comprasnet-fase-externa/api/v1/compras/" + e + "/participacao")`,
	}
	for de, para := range casos {
		if got := caminhoAPI(de); got != para {
			t.Errorf("caminhoAPI(%q) = %q, queria %q", de, got, para)
		}
	}
	if got := caminhoLogico("/comprasnet-disputa/api/v1/enums"); got != "/comprasnet-disputa/v1/enums" {
		t.Errorf("caminhoLogico = %q", got)
	}
	apiSemPrefixo.Store(true)
	if got := caminhoAPI("/comprasnet-disputa/api/v1/enums"); got != "/comprasnet-disputa/v1/enums" {
		t.Errorf("forma antiga: %q", got)
	}
	apiSemPrefixo.Store(false)
}

// Um Compras.gov.br que só conhece um dos formatos: o pedido acerta o formato sozinho (e fica nele).
func TestPedidoAcertaFormaDaAPI(t *testing.T) {
	for _, servidorNovo := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			novo := strings.Contains(r.URL.Path, "/api/")
			if novo != servidorNovo {
				w.WriteHeader(404)
				_, _ = w.Write([]byte("<html><body><h1>404 Not Found</h1>\nThe requested URL was not found.\n</body></html>"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"caminho":"` + r.URL.Path + `"}`))
		}))
		apiSemPrefixo.Store(servidorNovo) // começa no formato errado
		m := &motor{token: "x", httpc: srv.Client()}
		m.pAtual.Store(&ponte{cfg: configPonte{Compras: srv.URL}})
		status, dados, err := m.pedir("GET", "/comprasnet-disputa/v1/enums", nil)
		if err != nil || status != 200 || !strings.Contains(string(dados), `"ok":true`) {
			t.Fatalf("servidor novo=%v: pedir = %d %s %v", servidorNovo, status, dados, err)
		}
		if apiSemPrefixo.Load() == servidorNovo {
			t.Fatalf("servidor novo=%v: não ficou no formato que deu certo", servidorNovo)
		}
		r, err := m.requisicao("GET", "/comprasnet-fase-externa/v1/compras/em-disputa", "legadoAsp=false", "", nil, "")
		if err != nil || r.Status != 200 {
			t.Fatalf("servidor novo=%v: requisicao = %d %v", servidorNovo, r.Status, err)
		}
		srv.Close()
	}
	apiSemPrefixo.Store(false)
}
