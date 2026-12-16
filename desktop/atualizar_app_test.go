package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAtualizarAplicativo(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	arquivo := []byte("pacote da versão nova")
	soma := sha256.Sum256(arquivo)
	publicada := versaoPublicada{Versao: "99.0.0", Mac: "99.0.0", MacSha256: hex.EncodeToString(soma[:]), WindowsSha256: hex.EncodeToString(soma[:])}
	conteudo := arquivo
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/downloads/versao.json":
			_ = json.NewEncoder(w).Encode(publicada)
		case strings.HasPrefix(r.URL.Path, "/downloads/Montzion-"):
			_, _ = w.Write(conteudo)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if r := atualizarAplicativo(srv.URL); r["ok"] != true {
		t.Fatalf("versão nova conferida: %v", r)
	}
	atualizandoApp.TryLock() // o teste segue (no app de verdade ele fecharia aqui)
	atualizandoApp.Unlock()

	conteudo = []byte("arquivo alterado no caminho")
	if r := atualizarAplicativo(srv.URL); r["ok"] == true || !strings.Contains(r["erro"].(string), "não confere") {
		t.Fatalf("SHA-256 diferente tem que recusar: %v", r)
	}
	conteudo = arquivo

	publicada.Versao, publicada.Mac = versao, versao
	if r := atualizarAplicativo(srv.URL); r["ok"] == true || !strings.Contains(r["erro"].(string), "mais recente") {
		t.Fatalf("mesma versão: %v", r)
	}
	publicada.Versao, publicada.Mac, publicada.MacSha256, publicada.WindowsSha256 = "99.0.1", "99.0.1", "", ""
	if r := atualizarAplicativo(srv.URL); r["ok"] == true || !strings.Contains(r["erro"].(string), "conferência") {
		t.Fatalf("sem SHA-256 publicado: %v", r)
	}
	if !novaMaior("3.1.10", "3.1.9") || novaMaior("3.1.9", "3.1.10") || novaMaior("3.1.60", "3.1.60") {
		t.Fatal("comparação de versões")
	}
}
