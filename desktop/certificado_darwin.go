//go:build darwin

package main

// Login do gov.br com certificado digital (certificado.sso.acesso.gov.br): o site pede o certificado na própria
// conexão. Como no Safari, o Montzion mostra a janela do Mac para a pessoa escolher o certificado dela (A1 no
// Acesso às Chaves ou A3 no token/cartão) e o entrega ao WebKit para aquela conexão. O Montzion não lê a chave nem a
// senha do certificado: quem usa é o próprio sistema (que pode pedir a senha do Mac ou o PIN do token).

import (
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	desafioUsarCredencial = 0 // NSURLSessionAuthChallengeUseCredential
	desafioPadrao         = 1 // NSURLSessionAuthChallengePerformDefaultHandling
	desafioCancelar       = 2 // NSURLSessionAuthChallengeCancelAuthenticationChallenge
)

var (
	secCarregado        bool
	secItemCopyMatching func(query objc.ID, resultado *objc.ID) int32
	secLib              uintptr
)

func carregarSecurity() bool {
	if secCarregado {
		return secItemCopyMatching != nil
	}
	secCarregado = true
	lib, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		registrarLog("certificado: Security indisponível: %v", err)
		return false
	}
	secLib = lib
	purego.RegisterLibFunc(&secItemCopyMatching, lib, "SecItemCopyMatching")
	_, _ = purego.Dlopen("/System/Library/Frameworks/SecurityInterface.framework/SecurityInterface", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	return true
}

// constanteSec: o valor de uma constante do Security (ex.: kSecClass), que é um texto do sistema.
func constanteSec(nome string) objc.ID {
	p, err := purego.Dlsym(secLib, nome)
	if err != nil || p == 0 {
		return 0
	}
	return **(**objc.ID)(unsafe.Pointer(&p))
}

// identidadesDoMac: certificados com chave (identidades) do Acesso às Chaves e dos tokens/cartões conectados.
func identidadesDoMac() objc.ID {
	lista := classe("NSMutableArray").Send(sel("array"))
	if !carregarSecurity() {
		return lista
	}
	buscar := func(token bool) {
		// Uma constante que faltar no sistema derrubaria o Montzion (objeto vazio num dicionário): confere antes.
		for _, k := range []string{"kSecClassIdentity", "kSecClass", "kSecReturnRef", "kSecMatchLimitAll", "kSecMatchLimit"} {
			if constanteSec(k) == 0 {
				registrarLog("certificado: constante %s indisponível", k)
				return
			}
		}
		q := classe("NSMutableDictionary").Send(sel("dictionary"))
		q.Send(sel("setObject:forKey:"), constanteSec("kSecClassIdentity"), constanteSec("kSecClass"))
		q.Send(sel("setObject:forKey:"), classe("NSNumber").Send(sel("numberWithBool:"), true), constanteSec("kSecReturnRef"))
		q.Send(sel("setObject:forKey:"), constanteSec("kSecMatchLimitAll"), constanteSec("kSecMatchLimit"))
		if token {
			if grupo := constanteSec("kSecAttrAccessGroupToken"); grupo != 0 && constanteSec("kSecAttrAccessGroup") != 0 {
				q.Send(sel("setObject:forKey:"), grupo, constanteSec("kSecAttrAccessGroup"))
			} else {
				return
			}
		}
		var resultado objc.ID
		if st := secItemCopyMatching(q, &resultado); st == 0 && resultado != 0 {
			lista.Send(sel("addObjectsFromArray:"), resultado)
		}
	}
	buscar(false)
	buscar(true) // certificado A3 (token ou cartão)
	return lista
}

// desafioCertificado responde ao pedido de autenticação de uma página. Só o de certificado do cliente é tratado aqui;
// o resto segue o padrão do sistema.
func (a *appMac) desafioCertificado(desafio, bloco objc.ID) {
	espaco := desafio.Send(sel("protectionSpace"))
	metodo := textoGo(espaco.Send(sel("authenticationMethod")))
	if metodo != "NSURLAuthenticationMethodClientCertificate" {
		chamarBloco(bloco, desafioPadrao, 0)
		return
	}
	site := textoGo(espaco.Send(sel("host")))
	a.mu.Lock()
	escolhida := a.identidade
	a.mu.Unlock()
	if escolhida != 0 {
		credencial := classe("NSURLCredential").Send(sel("credentialWithIdentity:certificates:persistence:"), escolhida, objc.ID(0), uint(1))
		chamarBloco(bloco, desafioUsarCredencial, uintptr(credencial))
		return
	}
	ids := identidadesDoMac()
	n := objc.Send[uint](ids, sel("count"))
	registrarLog("certificado: %s pediu o certificado digital; %d certificado(s) com chave neste Mac", site, n)
	if n == 0 {
		caixaAlerta("Nenhum certificado digital foi encontrado neste Mac.\n\nSe o seu certificado é A3 (token ou cartão), conecte o token e tente de novo. Se é A1 (arquivo), instale-o no Acesso às Chaves (dois cliques no arquivo .pfx). Você também pode entrar no gov.br com o aplicativo gov.br ou com senha.", "OK")
		chamarBloco(bloco, desafioCancelar, 0)
		return
	}
	painel := classe("SFChooseIdentityPanel").Send(sel("sharedChooseIdentityPanel"))
	if painel == 0 {
		registrarLog("certificado: a janela de escolha do certificado não está disponível")
		chamarBloco(bloco, desafioPadrao, 0)
		return
	}
	mensagem := "O gov.br (" + site + ") pediu o seu certificado digital para entrar. Escolha o certificado:"
	if objc.Send[int](painel, sel("runModalForIdentities:message:"), ids, nsTexto(mensagem)) != 1 {
		registrarLog("certificado: escolha cancelada")
		chamarBloco(bloco, desafioCancelar, 0)
		return
	}
	identidade := painel.Send(sel("identity"))
	if identidade == 0 {
		chamarBloco(bloco, desafioCancelar, 0)
		return
	}
	identidade.Send(sel("retain"))
	a.mu.Lock()
	a.identidade = identidade // vale até fechar o Montzion (o gov.br pede de novo a cada conexão)
	a.mu.Unlock()
	registrarLog("certificado: escolhido para o login do gov.br")
	credencial := classe("NSURLCredential").Send(sel("credentialWithIdentity:certificates:persistence:"), identidade, objc.ID(0), uint(1))
	chamarBloco(bloco, desafioUsarCredencial, uintptr(credencial))
}
