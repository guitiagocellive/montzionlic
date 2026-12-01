package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync/atomic"
)

// Endereços da API do Compras.gov.br. Em 12/2026 o Compras.gov.br passou a servir as APIs com "/api" depois do nome
// do serviço: /comprasnet-fase-externa/v1/... virou /comprasnet-fase-externa/api/v1/... (o mesmo para disputa,
// mensagem, usuário, consultas, oportunidade e área de trabalho); o endereço antigo responde 404 em HTML. O resto do
// caminho não mudou. O código do aplicativo continua escrevendo os caminhos na forma antiga e a troca acontece só na
// saída (pedido direto do aplicativo ou script na janela do Compras). Se a forma nova der 404 em HTML e a antiga
// responder, o aplicativo volta para a antiga sozinho (e vice-versa).

// apiSemPrefixo: true = usar a forma antiga (sem "/api").
var apiSemPrefixo atomic.Bool

var servicoAPI = regexp.MustCompile(`/comprasnet-(fase-externa|disputa|mensagem|usuario|consultas|oportunidade|area-trabalho)/(v\d+/|public/)`)
var servicoAPINovo = regexp.MustCompile(`/comprasnet-(fase-externa|disputa|mensagem|usuario|consultas|oportunidade|area-trabalho)/api/(v\d+/|public/)`)

// caminhoAPI: o caminho (ou texto com caminhos) na forma que o Compras.gov.br usa agora.
func caminhoAPI(s string) string {
	if apiSemPrefixo.Load() {
		return servicoAPINovo.ReplaceAllString(s, "/comprasnet-$1/$2")
	}
	return servicoAPI.ReplaceAllString(s, "/comprasnet-$1/api/$2")
}

// caminhoLogico: tira o "/api" (a forma usada dentro do aplicativo, nas listas de endereços permitidos).
func caminhoLogico(s string) string {
	return servicoAPINovo.ReplaceAllString(s, "/comprasnet-$1/$2")
}

// ehCaminhoAPI: é um endereço de API do Compras.gov.br (em qualquer das duas formas)?
func ehCaminhoAPI(s string) bool {
	return servicoAPI.MatchString(s) || servicoAPINovo.MatchString(s)
}

// enderecoInexistente: 404 com página HTML (o servidor não conhece o caminho), não um "não encontrado" da API.
func enderecoInexistente(status int, corpo []byte) bool {
	return status == 404 && !json.Valid(corpo) && strings.Contains(strings.ToLower(string(corpo)), "<html")
}

// trocarFormaAPI: muda para a outra forma do endereço e devolve uma função que desfaz a troca.
func trocarFormaAPI() (desfazer func()) {
	antes := apiSemPrefixo.Load()
	apiSemPrefixo.Store(!antes)
	return func() { apiSemPrefixo.Store(antes) }
}

func nomeFormaAPI() string {
	if apiSemPrefixo.Load() {
		return "sem /api (forma antiga)"
	}
	return "com /api"
}
