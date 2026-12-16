package main

// Atualizar o aplicativo pelo botão da plataforma (Configurações › Aplicativo): o próprio Montzion baixa a versão
// nova do montzion.com.br, confere o SHA-256 publicado em versao.json (o arquivo chegou inteiro e é o publicado),
// troca a versão instalada e abre de novo. No Mac: troca o Montzion.app na pasta Aplicativos e apaga o antigo. No
// Windows: roda o instalador baixado, que fecha esta janela, instala e abre a versão nova.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type versaoPublicada struct {
	Versao        string `json:"versao"`
	Mac           string `json:"mac"`
	MacSha256     string `json:"macSha256"`
	WindowsSha256 string `json:"windowsSha256"`
}

var atualizandoApp sync.Mutex

// novaMaior: "3.1.10" > "3.1.9".
func novaMaior(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// arquivoDaAtualizacao: o que baixar neste sistema (caminho no site, versão e SHA-256 esperado).
func arquivoDaAtualizacao(v versaoPublicada) (caminho, versaoNova, sha string, err error) {
	switch runtime.GOOS {
	case "darwin":
		return "/downloads/Montzion-Mac.zip", v.Mac, v.MacSha256, nil
	case "windows":
		return "/downloads/Montzion-Instalador.exe", v.Versao, v.WindowsSha256, nil
	default:
		return "/downloads/Montzion-Mac.zip", v.Mac, v.MacSha256, nil // Linux: só para os testes
	}
}

// atualizarAplicativo baixa e confere a versão nova e passa para a troca (instalarAtualizacao, por sistema). Volta
// logo depois de começar a troca: em seguida o Montzion fecha e abre de novo na versão nova.
func atualizarAplicativo(base string) mapa {
	if !atualizandoApp.TryLock() {
		return mapa{"erro": "A atualização já está em andamento."}
	}
	liberar := true
	defer func() {
		if liberar {
			atualizandoApp.Unlock()
		}
	}()
	base = strings.TrimRight(base, "/")
	cli := &http.Client{Timeout: 20 * time.Second}
	r, err := cli.Get(fmt.Sprintf("%s/downloads/versao.json?agora=%d", base, time.Now().UnixNano()))
	if err != nil {
		return mapa{"erro": "Não consegui ver a versão publicada: " + err.Error()}
	}
	var v versaoPublicada
	err = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&v)
	r.Body.Close()
	if err != nil || r.StatusCode != 200 {
		return mapa{"erro": fmt.Sprintf("Não consegui ver a versão publicada (%d).", r.StatusCode)}
	}
	caminho, nova, sha, _ := arquivoDaAtualizacao(v)
	if nova == "" || !novaMaior(nova, versao) {
		return mapa{"erro": "Você já está na versão mais recente (" + versao + ")."}
	}
	if len(sha) != 64 {
		return mapa{"erro": "A versão " + nova + " ainda não tem a conferência de segurança publicada. Baixe pelo botão de download."}
	}
	pasta := filepath.Join(pastaInstalacao(), "atualizacao")
	_ = os.RemoveAll(pasta)
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return mapa{"erro": err.Error()}
	}
	destino := filepath.Join(pasta, filepath.Base(caminho))
	registrarLog("atualização: baixando a versão %s", nova)
	inicio := time.Now()
	if err := baixarConferindo(base+caminho+"?v="+nova, destino, sha); err != nil {
		registrarLog("atualização: %v", err)
		return mapa{"erro": "Não consegui baixar a versão nova: " + err.Error()}
	}
	registrarLog("atualização: versão %s baixada e conferida em %.1f s", nova, time.Since(inicio).Seconds())
	if err := instalarAtualizacao(destino, nova); err != nil {
		registrarLog("atualização: %v", err)
		return mapa{"erro": err.Error()}
	}
	liberar = false // o Montzion vai fechar; não começa outra
	return mapa{"ok": true, "versao": nova}
}

// baixarConferindo baixa para o arquivo e confere o SHA-256 (apaga se não bater).
func baixarConferindo(endereco, destino, sha string) error {
	cli := &http.Client{Timeout: 10 * time.Minute}
	r, err := cli.Get(endereco)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("o site respondeu %d", r.StatusCode)
	}
	f, err := os.Create(destino)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 500<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(destino)
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha) {
		os.Remove(destino)
		return errors.New("o arquivo baixado não confere com o publicado (download incompleto ou alterado); tente de novo")
	}
	return nil
}
