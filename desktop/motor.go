package main

// Motor do robô de lances (roda dentro do aplicativo, não na página).
//
//   - Sessão: lê o token da sala de disputa na janela do Compras.gov.br (escondida depois do login) e
//     renova se ele vencer.
//   - Tempo real: conecta no mesmo canal STOMP/WebSocket da sala oficial e recebe cada lance novo na hora.
//   - Robô: a cada aviso (e a cada 100 ms, para o cronômetro) decide e envia o lance direto ao Compras.gov.br,
//     sem esperar a página. A página Disputas só mostra o painel e manda a configuração.
//   - Pedidos: direto do aplicativo (mais rápido); se falharem, pela própria janela do Compras.gov.br.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type itemMotor struct {
	bruto        map[string]any
	recebidoEm   time.Time // quando o tempo restante chegou
	atualizadoEm time.Time // último aviso/leitura (para medir o tempo de reação)
	// O item passou por uma etapa de lances: o fim da disputa é reconhecido mesmo se ele passar antes por
	// "Aguardando encerramento" (FE) ou outra fase intermediária (antes só valia etapa de lances → encerrada).
	teveLances bool
}

type compraMotor struct {
	chave    string
	info     map[string]any
	itens    map[int]*itemMotor
	lida     bool
	lidaEm   time.Time
	esperar  time.Time // depois de 429
	erro     string
	inscrita bool
	qtdLog   int // última quantidade de itens em disputa registrada no log (para o diagnóstico)
	// Algum item passou pelo encerramento aleatório ou pela etapa fechada: a compra é do modo aberto-fechado.
	abertoFechado bool
	// Itens de dentro dos grupos (grupo → item), de que grupo é cada item e quando foram lidos (grupo.go).
	subitens map[int]map[int]*subitemMotor
	subGrupo map[int]int
	subLidos map[int]time.Time
	subLendo map[int]bool
	subErro  map[int]string
	// Quantidade de cada item do grupo (grupo → item → quantidade) quando a sala de disputa não manda: lida da
	// lista de itens do grupo (fase externa) ou deduzida dos totais do grupo. Não muda durante a disputa.
	subQtd      map[int]map[int]float64
	subQtdBusca map[int]time.Time
	// Quando o robô deu os últimos lances em cada grupo (o total do grupo no Compras pode demorar um instante).
	grupoEnviado map[int]time.Time
}

// ehAbertoFechado: no modo aberto-fechado a etapa aberta dura 15 min + encerramento aleatório e lance NÃO prorroga
// o cronômetro (o "ganhar tempo" só gastaria lance). Reconhece pelo modo de disputa da lista, quando vem, ou por já
// ter visto um item da compra no encerramento aleatório (AL) ou na etapa fechada (AF/LF).
func (c *compraMotor) ehAbertoFechado() bool {
	if c == nil {
		return false
	}
	if c.abertoFechado {
		return true
	}
	for _, k := range []string{"descricaoModoDisputa", "modoDisputa", "nomeModoDisputa"} {
		t := strings.ToLower(textoDe(c.info[k]))
		if i, j := strings.Index(t, "aberto"), strings.Index(t, "fechado"); i >= 0 && j > i {
			return true
		}
	}
	return false
}

type registroLance struct {
	ID       int64   `json:"id"`
	Compra   string  `json:"compra"`
	Item     int     `json:"item"`
	Valor    float64 `json:"valor"`
	OK       bool    `json:"ok"`
	Mensagem string  `json:"mensagem"`
	Em       int64   `json:"em"`
	ReacaoMs int64   `json:"reacaoMs"`
	PedidoMs int64   `json:"pedidoMs,omitempty"` // só o pedido ao Compras.gov.br (envio → resposta)
	Posicao  int     `json:"posicao,omitempty"`  // colocação que o lance buscava
	Tipo     string  `json:"tipo,omitempty"`
}

type mensagemItem struct {
	Texto string `json:"texto"`
	Erro  bool   `json:"erro,omitempty"`
}

type motor struct {
	// A ponte (ligação com o navegador) de agora. Se a ligação cair e voltar, o mesmo motor segue com a ponte nova
	// (sessão, lista de disputas, lances e classificação continuam): antes cada religação criava outro motor e o
	// antigo seguia rodando com a configuração velha.
	pAtual  atomic.Pointer[ponte]
	iniciou sync.Once
	mu      sync.Mutex

	compras map[string]*compraMotor
	// Modo de disputa de cada compra mandado pela página (dados abertos do Compras.gov.br): "aberto-fechado"...
	modos       map[string]string
	ordem       []string
	descartadas int
	config      map[string]configItem
	mensagens   map[string]mensagemItem
	enviando    map[string]time.Time
	fechadaOK   map[string]bool
	lances      []registroLance
	seqLance    int64
	ultimo      *registroLance

	token, refresh, cnpj, userAgent string
	versaoSistema, plataforma       string
	expira                          time.Time
	tokenLidoEm                     time.Time

	fase, aviso    string
	listaEm        time.Time
	buscandoLista  bool
	entrandoDesde  time.Time
	escondeuPortal bool
	mostrouPortal  bool // já mostrou a janela do Compras para a pessoa abrir a sala sozinha

	httpc        *http.Client
	diretoAte    time.Time // até quando usar a janela em vez do pedido direto
	stomp        *clienteStomp
	inscricoes   map[string]string // destino -> compra
	tempoReal    bool
	ultimoPedido time.Time

	acomp acompanhamento // aba Acompanhamento (participações, itens, mensagens)

	ranking  map[string]*classificacaoItem // classificação (melhor lance de cada participante) por item
	recentes map[string][]registroLance
	// Resultado de cada disputa que acabou (para a tela mostrar em que posição ficamos em cada item).
	resultados  []resultadoDisputa
	fimVisto    map[string]bool
	enumsRodada map[string]string        // situacaoParticipacaoRodada: valor -> nome (CONVOCADO, PARTICIPANTE_NAO_CONVOCADO_FASE_FECHADA...)
	passoConc   map[string]bool          // itens em que o Compras exigiu o intervalo também sobre o concorrente
	ultimos     map[string]registroLance // último lance enviado por item (com a resposta do Compras.gov.br)
	// Lance a caminho do Compras.gov.br em cada item (desde quando e com que valor) e lances recusados seguidos:
	// na reta final o robô não fica parado esperando uma resposta lenta nem 700 ms depois de uma recusa.
	enviandoDesde map[string]time.Time
	enviandoValor map[string]float64
	recusas       map[string]int
	// Valores que o robô mandou nos últimos segundos em cada item (a caminho ou aceitos). O aviso do tempo real diz
	// só o novo melhor lance, sem dizer de quem é: um melhor lance igual a um destes é NOSSO (o Compras não aceita
	// dois lances de mesmo valor). Sem isso, com a resposta do Compras atrasada, o robô cobria o próprio lance.
	meusValores map[string][]valorEnviado
	// Último lance nosso aceito pelo Compras.gov.br em cada item. Por alguns segundos ele vale mais que o "nosso lance"
	// que chega nas leituras: a resposta do próprio lance ou um aviso atrasado podem trazer o valor de antes, e o robô
	// mandava o mesmo valor de novo (recusado: "deve ser melhor que seu último lance").
	renovouEm          time.Time // última renovação do token feita pelo aplicativo
	classifEmAndamento int       // leituras da classificação em andamento (todos os itens)
	aceitos            map[string]valorEnviado
	// Ganhar tempo: liberado quando o cronômetro passa dos 10 s finais; gasto ao dar o lance (um por rodada).
	tempoArmado map[string]bool
	passosGT    map[string]int // lances de ganhar tempo recusados seguidos (desce um intervalo a mais)
}

type valorEnviado struct {
	valor float64
	em    time.Time
}

func novoMotor(p *ponte) *motor {
	m := &motor{
		compras: map[string]*compraMotor{}, config: map[string]configItem{}, mensagens: map[string]mensagemItem{},
		enviando: map[string]time.Time{}, fechadaOK: map[string]bool{}, inscricoes: map[string]string{}, ranking: map[string]*classificacaoItem{}, ultimos: map[string]registroLance{}, recentes: map[string][]registroLance{}, fimVisto: map[string]bool{}, passoConc: map[string]bool{},
		enviandoDesde: map[string]time.Time{}, enviandoValor: map[string]float64{}, recusas: map[string]int{}, meusValores: map[string][]valorEnviado{}, aceitos: map[string]valorEnviado{}, tempoArmado: map[string]bool{}, passosGT: map[string]int{},
		fase: "sem-login", versaoSistema: "6.4.4", plataforma: "WEB",
		// HTTP/2 (quando o Compras.gov.br aceita): o lance vai pela conexão já aberta, mesmo com outras leituras em
		// andamento, sem esperar um aperto de mão TLS novo (100–300 ms a mais justamente nos segundos finais).
		httpc: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 8, IdleConnTimeout: 5 * time.Minute}},
	}
	m.pAtual.Store(p)
	m.carregarConfig()
	m.carregarCacheAcomp()
	return m
}

// pt: a ponte de agora.
func (m *motor) pt() *ponte { return m.pAtual.Load() }

// Rodar liga os ciclos do motor (uma vez só por motor, mesmo com a ponte religada).
func (m *motor) Rodar() { m.iniciou.Do(m.rodar) }

func (m *motor) rodar() {
	go m.cicloSessao()
	go m.cicloTempoReal()
	go m.cicloLeitura()
	go m.cicloRobo()
	go m.cicloCaptchaPronto()
	go m.cicloAcompanhamento()
	go m.cicloCacheAcomp()
	go m.cicloColetorPropostas()
}

func chaveItem(compra string, numero int) string { return compra + ":" + strconv.Itoa(numero) }

// ---------- configuração (vem da página; guardada no computador para o robô seguir sem a página) ----------

func (m *motor) arquivoConfig() string { return filepath.Join(pastaInstalacao(), "robo.json") }

func (m *motor) carregarConfig() {
	dados, err := os.ReadFile(m.arquivoConfig())
	if err == nil {
		_ = json.Unmarshal(dados, &m.config)
	}
}

// DefinirModos: modo de disputa por compra (a página lê nos dados abertos e manda junto com a configuração).
func (m *motor) DefinirModos(modos map[string]string) {
	m.mu.Lock()
	if m.modos == nil {
		m.modos = map[string]string{}
	}
	for k, v := range modos {
		m.modos[k] = strings.ToLower(strings.TrimSpace(v))
	}
	m.mu.Unlock()
}

// abertoFechado (com m.mu travado): pela compra (lista/fase vista) ou pelo modo mandado pela página.
func (m *motor) abertoFechado(chave string) bool {
	return m.compras[chave].ehAbertoFechado() || m.modos[chave] == "aberto-fechado"
}

func (m *motor) Configurar(itens map[string]configItem) {
	m.mu.Lock()
	antes := m.config
	m.config = itens
	marcarMudancasConfig(antes, itens)
	for k, c := range itens {
		if !c.Ligado {
			delete(m.fechadaOK, k)
		}
	}
	dados, _ := json.Marshal(m.config)
	m.mu.Unlock()
	_ = os.MkdirAll(pastaInstalacao(), 0o755)
	_ = os.WriteFile(m.arquivoConfig(), dados, 0o644)
	m.avaliarTodos()
}

// ---------- sessão ----------

var paginaDeLoginOuRetorno = regexp.MustCompile(`(?i)/seguro/loginPortal|acesso\.gov\.br|landing_sso`)

func lerJWT(token string) (cnpj string, exp time.Time) {
	partes := strings.Split(token, ".")
	if len(partes) < 2 {
		return "", time.Time{}
	}
	dados, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(partes[1], "="))
	if err != nil {
		return "", time.Time{}
	}
	var v struct {
		Fornecedor any     `json:"identificacao_fornecedor"`
		Exp        float64 `json:"exp"`
	}
	_ = json.Unmarshal(dados, &v)
	if v.Exp > 0 {
		exp = time.Unix(int64(v.Exp), 0)
	}
	return identificacaoFornecedor(v.Fornecedor), exp
}

var formatoIdentLogado sync.Once

// identificacaoFornecedor: CNPJ/CPF só com números, como o Compras.gov.br usa nas propostas e nos endereços.
// No token ele pode vir com pontuação ("12.345.678/0001-99") ou como número (que perde os zeros à esquerda).
func identificacaoFornecedor(v any) string {
	bruto := ""
	switch x := v.(type) {
	case float64:
		bruto = strconv.FormatFloat(x, 'f', 0, 64)
	case json.Number:
		bruto = x.String()
	default:
		bruto = textoDe(v)
	}
	d := soDigitos(bruto)
	if l := len(d); l > 11 && l < 14 {
		d = strings.Repeat("0", 14-l) + d // CNPJ que veio como número
	} else if l > 0 && l < 11 {
		d = strings.Repeat("0", 11-l) + d // CPF que veio como número
	}
	formatoIdentLogado.Do(func() {
		registrarLog("identificação do fornecedor no login: tipo %T, %d caracteres, %d dígitos", v, len(bruto), len(d))
	})
	return d
}

func (m *motor) definirFase(fase, aviso string) {
	m.mu.Lock()
	if m.fase != fase {
		registrarLog("robô: %s %s", fase, aviso)
	}
	m.fase, m.aviso = fase, aviso
	m.mu.Unlock()
}

func (m *motor) cicloSessao() {
	for {
		m.verSessao()
		m.mu.Lock()
		logado := m.token != ""
		m.mu.Unlock()
		if logado {
			time.Sleep(5 * time.Second)
		} else {
			time.Sleep(500 * time.Millisecond) // esperando o login: percebe logo que a pessoa entrou
		}
	}
}

func (m *motor) verSessao() {
	a := m.pt().sessaoLogada(true)
	if a == nil {
		m.mu.Lock()
		tinha := m.token != ""
		// Ponte religada há pouco: as janelas ainda estão sendo reencontradas. A sessão continua valendo (o lance vai
		// direto ao Compras.gov.br); só é dada como perdida se a janela não aparecer em 20 s.
		if tinha && time.Since(m.pt().criadaEm) < 20*time.Second {
			m.mu.Unlock()
			return
		}
		m.token, m.refresh = "", ""
		m.mu.Unlock()
		if tinha {
			registrarLog("robô: sessão da sala de disputa perdida")
		}
		m.verLogin()
		return
	}
	saida, err := m.pt().avaliar(a.sessao, `JSON.stringify({a: sessionStorage.getItem("accessToken") || "", r: sessionStorage.getItem("refreshToken") || "", ua: navigator.userAgent})`, 3*time.Second)
	if err != nil {
		return
	}
	var v struct{ A, R, UA string }
	if json.Unmarshal([]byte(saida), &v) != nil || v.A == "" {
		return
	}
	cnpj, exp := lerJWT(v.A)
	m.mu.Lock()
	novoLogin := m.token == ""
	mudouToken := m.token != v.A
	m.token, m.refresh, m.userAgent, m.tokenLidoEm = v.A, v.R, v.UA, time.Now()
	if cnpj != "" {
		m.cnpj = cnpj
	}
	m.expira = exp
	precisaLista := novoLogin || (m.listaEm.IsZero() && !m.buscandoLista)
	m.mu.Unlock()
	if novoLogin {
		acompPrimeiraLeitura.Store(true)
		querCaptchaParaAcomp(40 * time.Second)
		acordarAcompanhamento() // a tela mostra a leitura guardada: lê as participações já, sem esperar o ciclo
	}
	if mudouToken && !novoLogin {
		registrarLog("robô: token renovado pela sala de disputa")
	}
	// Renova antes de vencer. A sessão do Compras.gov.br dura uns 10 min e, esperando vencer, a renovação caía às vezes
	// bem nos segundos finais (o lance voltava 401). Faltando 90 s, o aplicativo renova (se a sala ainda não renovou).
	if !exp.IsZero() && time.Until(exp) < 90*time.Second && v.R != "" {
		m.mu.Lock()
		recente := time.Since(m.renovouEm) < 30*time.Second
		m.mu.Unlock()
		if !recente {
			m.renovarToken(a)
		}
	}
	if precisaLista {
		m.definirFase("buscando", "Buscando suas disputas no Compras.gov.br…")
		go m.atualizarLista()
	}
}

// Ainda sem sessão na sala de disputa: acompanha o login e, quando o gov.br devolve para o Compras.gov.br,
// esconde a janela e entra sozinho na sala (como no Siga Pregão).
func (m *motor) verLogin() {
	portalLogado := false
	for _, a := range m.pt().janelasCompras("portal") {
		if !paginaDeLoginOuRetorno.MatchString(a.url) {
			portalLogado = true
		}
	}
	janelas := len(m.pt().janelasCompras("compras", "portal", "login")) > 0
	m.mu.Lock()
	esconder := portalLogado && !m.escondeuPortal && m.pt().esconderCompras != nil
	if portalLogado {
		m.escondeuPortal = true
		if m.entrandoDesde.IsZero() {
			m.entrandoDesde = time.Now()
		}
	} else {
		m.entrandoDesde = time.Time{}
	}
	desde := m.entrandoDesde
	if !janelas {
		m.escondeuPortal = false
		m.mostrouPortal = false
	}
	mostrou := m.mostrouPortal
	m.mu.Unlock()
	switch {
	case portalLogado:
		if esconder {
			m.pt().esconderCompras()
			registrarLog("robô: login no gov.br feito; janela escondida, entrando na sala de disputa")
		}
		m.pt().abrirSalaPeloPortal()
		// O portal pediu para escolher a empresa/perfil: mostra a janela na hora (escondida, ninguém escolhe).
		m.pt().mu.Lock()
		pedeEscolha := m.pt().portalPedeEscolha
		m.pt().mu.Unlock()
		if pedeEscolha {
			if !mostrou && m.pt().abrirCompras != nil {
				m.mu.Lock()
				m.mostrouPortal = true
				m.mu.Unlock()
				m.pt().abrirCompras()
				registrarLog("robô: o portal pede para escolher a empresa/perfil; janela do Compras.gov.br mostrada")
			}
			m.definirFase("entrando", "O Compras.gov.br está pedindo para escolher a empresa (ou perfil). Escolha na janela que abriu: o robô segue sozinho depois.")
			return
		}
		// Se a sala não abrir sozinha em 40 s, mostra a janela (uma vez) para a pessoa abrir pelo menu;
		// o robô continua tentando e segue sozinho assim que a sala tiver sessão.
		if !mostrou && time.Since(desde) > 40*time.Second && m.pt().abrirCompras != nil {
			m.mu.Lock()
			m.mostrouPortal = true
			m.mu.Unlock()
			m.pt().abrirCompras()
			registrarLog("robô: a sala de disputa não abriu sozinha em 40 s; janela do Compras.gov.br mostrada")
			mostrou = true
		}
		if mostrou {
			m.definirFase("entrando", "Não consegui abrir a sala de disputa sozinho. Na janela do Compras.gov.br, abra a sala de disputa (menu Compras → Acompanhar/Disputa): o robô segue sozinho assim que ela abrir.")
		} else {
			m.definirFase("entrando", "Login feito. Entrando na sala de disputa…")
		}
	case janelas:
		m.definirFase("aguardando-login", "Entre com a sua conta gov.br na janela que abriu.")
	default:
		m.definirFase("sem-login", "")
	}
}

var renovandoToken sync.Mutex

func (m *motor) renovarToken(a *sessaoAlvo) {
	// Uma renovação por vez: vários pedidos recebendo 401 juntos renovavam ao mesmo tempo (com o mesmo refresh token).
	renovandoToken.Lock()
	defer renovandoToken.Unlock()
	m.mu.Lock()
	refresh := m.refresh
	jaRenovado := time.Since(m.renovouEm) < 5*time.Second
	m.mu.Unlock()
	if jaRenovado {
		return // outro pedido acabou de renovar
	}
	req, _ := http.NewRequest("PUT", strings.TrimRight(m.pt().cfg.Compras, "/")+caminhoAPI("/comprasnet-usuario/v2/sessao/fornecedor/retoken"), nil)
	m.cabecalhos(req, refresh)
	r, err := m.httpc.Do(req)
	if err != nil {
		registrarLog("robô: não renovou o token: %v", err)
		return
	}
	defer r.Body.Close()
	var v struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	if r.StatusCode != 200 || json.NewDecoder(r.Body).Decode(&v) != nil || v.AccessToken == "" {
		registrarLog("robô: renovação do token recusada (%d)", r.StatusCode)
		return
	}
	_, _ = m.pt().avaliar(a.sessao, fmt.Sprintf(`sessionStorage.setItem("accessToken", %s); %s; "ok"`, jsTexto(v.AccessToken),
		map[bool]string{true: fmt.Sprintf(`sessionStorage.setItem("refreshToken", %s)`, jsTexto(v.RefreshToken)), false: "0"}[v.RefreshToken != ""]), 3*time.Second)
	cnpj, exp := lerJWT(v.AccessToken)
	m.mu.Lock()
	m.token, m.expira = v.AccessToken, exp
	if v.RefreshToken != "" {
		m.refresh = v.RefreshToken
	}
	if cnpj != "" {
		m.cnpj = cnpj
	}
	m.renovouEm = time.Now()
	m.mu.Unlock()
	registrarLog("robô: token renovado pelo aplicativo")
}

// ---------- pedidos ao Compras.gov.br ----------

func (m *motor) cabecalhos(req *http.Request, token string) {
	m.mu.Lock()
	ua, versao, plataforma := m.userAgent, m.versaoSistema, m.plataforma
	m.mu.Unlock()
	base := strings.TrimRight(m.pt().cfg.Compras, "/")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Device-Platform", plataforma)
	req.Header.Set("X-Version-Number", versao)
	req.Header.Set("Origin", base)
	req.Header.Set("Referer", base+"/comprasnet-web/seguro/fornecedor/disputa")
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
}

// pedir: direto do aplicativo; se o direto falhar (rede/bloqueio), usa a janela do Compras.gov.br.
func (m *motor) pedir(metodo, caminho string, corpo any) (int, []byte, error) {
	m.mu.Lock()
	token := m.token
	usarJanela := time.Now().Before(m.diretoAte)
	m.mu.Unlock()
	if token == "" {
		return 0, nil, fmt.Errorf("sem sessão no Compras.gov.br")
	}
	// Lance: na reta final 8 s esperando é tempo perdido. Espera no máximo 3 s (pela mesma conexão já aberta) e, se não
	// vier resposta, NÃO reenvia pela janela: o Compras.gov.br pode ter recebido o lance, e o reenvio chegava segundos
	// depois (ou repetido). O robô relê o item e decide de novo (se o lance entrou, aparece na leitura).
	lance := metodo == "POST" && strings.HasSuffix(caminho, "/lances")
	cliente := m.httpc
	if lance && m.httpc != nil {
		cliente = &http.Client{Transport: m.httpc.Transport, Timeout: 3 * time.Second}
	}
	if !usarJanela {
		var b []byte
		if corpo != nil {
			b, _ = json.Marshal(corpo)
		}
		uma := func() (int, []byte, error) {
			var leitor io.Reader
			if b != nil {
				leitor = bytes.NewReader(b)
			}
			req, _ := http.NewRequest(metodo, strings.TrimRight(m.pt().cfg.Compras, "/")+caminhoAPI(caminho), leitor)
			m.cabecalhos(req, token)
			envio := time.Now()
			r, err := cliente.Do(req)
			if err != nil && cliente != nil && metodo == "GET" && conexaoVelha(err) {
				// Rede do computador mudou: conexão nova e uma tentativa a mais (só leitura; lance nunca é repetido).
				if t, ok := cliente.Transport.(interface{ CloseIdleConnections() }); ok {
					t.CloseIdleConnections()
				}
				req2, _ := http.NewRequest(metodo, req.URL.String(), nil)
				req2.Header = req.Header.Clone()
				envio = time.Now()
				r, err = cliente.Do(req2)
			}
			if err != nil {
				return 0, nil, err
			}
			amostraRelogio(r.Header.Get("Date"), envio, time.Now())
			dados, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
			r.Body.Close()
			return r.StatusCode, dados, nil
		}
		status, dados, err := uma()
		if err == nil && enderecoInexistente(status, dados) && ehCaminhoAPI(caminho) {
			// O Compras.gov.br não conhece o endereço nesta forma: tenta a outra (com ou sem "/api").
			desfazer := trocarFormaAPI()
			if s2, d2, e2 := uma(); e2 == nil && !enderecoInexistente(s2, d2) {
				registrarLog("compras: endereços da API agora %s", nomeFormaAPI())
				status, dados = s2, d2
			} else {
				desfazer()
			}
		}
		if err == nil {
			if status == 429 {
				acionarFreio(caminho)
			}
			bloqueado := (status == 403 || status == 0) && !json.Valid(dados)
			if !bloqueado {
				return status, dados, nil
			}
			err = fmt.Errorf("bloqueado (%d)", status)
		}
		m.mu.Lock()
		jaNaJanela := time.Now().Before(m.diretoAte)
		m.diretoAte = time.Now().Add(5 * time.Minute)
		m.mu.Unlock()
		if !jaNaJanela { // vários pedidos falham juntos: registra uma vez só
			registrarLog("robô: pedido direto falhou (%v); usando a janela do Compras.gov.br por 5 min", err)
		}
		if lance {
			return 0, nil, fmt.Errorf("o Compras.gov.br não respondeu ao lance a tempo (%v)", err)
		}
	}
	status, dados, err := m.pt().api(metodo, caminho, corpo)
	return status, []byte(dados), err
}

// ---------- lista de compras ----------

var situacoesSemDisputa = map[string]bool{"RE": true, "AN": true, "FR": true, "DE": true}
var fasesCompraSemDisputa = map[string]bool{"4": true, "5": true, "6": true}

func soDigitos(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func preencher(s string, n int) string {
	for len(s) < n {
		s = "0" + s
	}
	return s
}

func chaveDaCompraInfo(b map[string]any) string {
	if c := textoDe(b["chaveCompra"]); c != "" {
		return c
	}
	uasg := soDigitos(textoDe(numeroInteiro(firstNonNil(b["numeroUasg"], b["uasg"], b["codigoUasg"], b["codigoUnidade"]))))
	mod := soDigitos(textoDe(numeroInteiro(firstNonNil(b["modalidade"], b["codigoModalidade"]))))
	numero := soDigitos(textoDe(numeroInteiro(firstNonNil(b["numeroCompra"], b["numero"]))))
	ano := soDigitos(textoDe(numeroInteiro(firstNonNil(b["anoCompra"], b["ano"]))))
	if uasg == "" || mod == "" || numero == "" || len(ano) != 4 {
		return ""
	}
	return preencher(uasg, 6) + preencher(mod, 2) + preencher(numero, 5) + ano
}

func firstNonNil(v ...any) any {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}

// números do JSON vêm como float64 ("170007" e não "170007.000000").
func numeroInteiro(v any) any {
	if f, ok := v.(float64); ok {
		return strconv.FormatInt(int64(f), 10)
	}
	return v
}

func compraEncerrada(b map[string]any) bool {
	return situacoesSemDisputa[textoDe(b["situacaoCompraFaseExterna"])] || fasesCompraSemDisputa[textoDe(numeroInteiro(b["faseCompraFaseExterna"]))]
}

func (m *motor) atualizarLista() {
	m.mu.Lock()
	if m.buscandoLista {
		m.mu.Unlock()
		return
	}
	m.buscandoLista = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.buscandoLista = false
		m.mu.Unlock()
	}()
	a := m.pt().sessaoLogada(false)
	if a == nil {
		return
	}
	// Logo depois do login, sem robô ligado: deixa a 1ª leitura do Acompanhamento passar na frente (o captcha é um
	// por vez). No máximo 30 s.
	if !m.algumRoboLigado() {
		for i := 0; i < 60 && acompPrimeiraLeitura.Load(); i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}
	// Direto do aplicativo (segundos); a página do Compras.gov.br só se o direto falhar.
	bruto, err := m.buscarListaDireta()
	if err != nil {
		registrarLog("robô: lista direta falhou (%v); usando a página", err)
		bruto, err = m.pt().buscarLista(a)
	}
	if err != nil {
		m.definirFase("erro-lista", err.Error())
		m.mu.Lock()
		m.listaEm = time.Now() // tenta de novo no próximo ciclo
		m.mu.Unlock()
		return
	}
	var lista []map[string]any
	_ = json.Unmarshal(bruto, &lista)
	// Junta as participações que o Acompanhamento sabe que estão na etapa Disputa (3) ou com disputa agendada
	// (99): a lista "em disputa" do Compras.gov.br às vezes não traz todas.
	extras := m.comprasEmDisputaDoAcompanhamento()
	ja := map[string]bool{}
	for _, info := range lista {
		ja[chaveDaCompraInfo(info)] = true
	}
	somadas := 0
	for _, info := range extras {
		if k := chaveDaCompraInfo(info); k != "" && !ja[k] {
			ja[k] = true
			lista = append(lista, info)
			somadas++
		}
	}
	if somadas > 0 {
		registrarLog("robô: %d compra(s) em disputa vieram do Acompanhamento (não estavam na lista do Compras.gov.br)", somadas)
	}
	m.mu.Lock()
	vistas := map[string]bool{}
	ordem := []string{}
	descartadas := 0
	for _, info := range lista {
		chave := chaveDaCompraInfo(info)
		if chave == "" || vistas[chave] {
			continue
		}
		vistas[chave] = true
		if compraEncerrada(info) {
			descartadas++
			continue
		}
		c := m.compras[chave]
		if c == nil {
			c = &compraMotor{chave: chave, itens: map[int]*itemMotor{}, qtdLog: -1}
			m.compras[chave] = c
		}
		c.info = info
		ordem = append(ordem, chave)
	}
	// Compras que saíram da lista: ficam só se houver robô ligado nelas.
	for chave := range m.compras {
		if vistas[chave] && !compraEncerrada(m.compras[chave].info) {
			continue
		}
		if !m.roboNaCompra(chave) {
			delete(m.compras, chave)
		} else if !vistas[chave] {
			ordem = append(ordem, chave)
		}
	}
	m.ordem, m.descartadas, m.listaEm = ordem, descartadas, time.Now()
	m.mu.Unlock()
	registrarLog("robô: %d compra(s) na lista (%d encerradas ficaram de fora)", len(ordem), descartadas)
	m.definirFase("pronto", "")
	m.inscreverTodas()
	m.mu.Lock()
	semEnums := m.enumsRodada == nil
	m.mu.Unlock()
	if semEnums {
		go m.carregarEnumsRodada()
	}
}

func (m *motor) roboNaCompra(chave string) bool {
	for k, c := range m.config {
		if c.Ligado && strings.HasPrefix(k, chave+":") {
			return true
		}
	}
	return false
}

// ---------- itens: leitura e avisos ----------

// mesclar aplica um item (lido ou recebido) na compra. Devolve a chave do item.
func (m *motor) mesclar(c *compraMotor, novo map[string]any, agora time.Time) string {
	n := numeroDe(novo["numero"])
	if n == nil {
		return ""
	}
	// Item de dentro de um grupo: fica com o grupo (o robô reavalia o grupo).
	if k, sub := m.mesclarSub(c, novo, agora); sub {
		return k
	}
	it := c.itens[int(*n)]
	if it == nil {
		it = &itemMotor{bruto: map[string]any{}}
		c.itens[int(*n)] = it
	}
	faseAntes := textoDe(it.bruto["fase"])
	for k, v := range novo {
		it.bruto[k] = v
	}
	faseAgora := textoDe(it.bruto["fase"])
	if fasesDeLance[faseAntes] || fasesDeLance[faseAgora] {
		it.teveLances = true
	}
	if faseAgora == "AL" || faseAgora == "AF" || faseAgora == "LF" {
		c.abertoFechado = true
	}
	if faseAgora == "E" && faseAntes != "E" && it.teveLances {
		m.fimDaDisputa(c.chave, int(*n))
	}
	if _, ok := novo["tempoRestanteEmSegundos"]; ok {
		it.recebidoEm = agora
	}
	it.atualizadoEm = agora
	marcarMelhor(chaveItem(c.chave, int(*n)), it, m.ehMeuValor(chaveItem(c.chave, int(*n)), valorDe(it.bruto["melhorValorGeral"])))
	return chaveItem(c.chave, int(*n))
}

func (m *motor) lerItens(chave string) {
	status, dados, err := m.pedir("GET", "/comprasnet-disputa/v1/compras/"+url.PathEscape(chave)+"/itens/em-disputa", nil)
	agora := time.Now()
	m.mu.Lock()
	c := m.compras[chave]
	if c == nil {
		m.mu.Unlock()
		return
	}
	c.lidaEm = agora
	switch {
	case err != nil:
		c.erro = err.Error()
	case status == 429:
		espera := 10 * time.Second
		if m.roboNaCompra(chave) {
			espera = 2 * time.Second
		}
		c.esperar = agora.Add(espera)
		c.erro = "O Compras.gov.br pediu para ir mais devagar; tentando de novo em instantes."
	case status == 401 || status == 403:
		c.erro = "Sessão do Compras.gov.br expirada: clique em Entrar no Compras.gov.br."
	case status != 200:
		c.erro = fmt.Sprintf("O Compras.gov.br respondeu %d: %s", status, mensagemErro(dados))
	default:
		var itens []map[string]any
		if json.Unmarshal(dados, &itens) != nil {
			var obj struct {
				Itens []map[string]any `json:"itens"`
			}
			_ = json.Unmarshal(dados, &obj)
			itens = obj.Itens
		}
		c.erro, c.lida = "", true
		if len(itens) != c.qtdLog {
			// Na 1ª leitura só registra quem tem itens em disputa (antes eram dezenas de "0 item(ns)" a cada login).
			if c.qtdLog >= 0 || len(itens) > 0 {
				registrarLog("robô: compra %s: %d item(ns) em disputa agora", mascararNumeros(chave), len(itens))
			}
			c.qtdLog = len(itens)
		}
		presentes := map[int]bool{}
		chaves := []string{}
		for _, it := range itens {
			if k := m.mesclar(c, it, agora); k != "" {
				chaves = append(chaves, k)
				presentes[int(*numeroDe(it["numero"]))] = true
			}
		}
		m.talvezLerSubitens(c, agora)
		// Saiu da lista "em disputa": a disputa do item acabou.
		for n, it := range c.itens {
			if f := textoDe(it.bruto["fase"]); !presentes[n] && f != "E" && (fasesDeLance[f] || it.teveLances) {
				it.bruto["fase"] = "E"
				m.fimDaDisputa(chave, n)
			}
		}
		m.mu.Unlock()
		for _, k := range chaves {
			m.avaliar(k)
		}
		return
	}
	m.mu.Unlock()
}

// Leituras pela API: no começo (para saber o que está em disputa), de segurança enquanto o tempo real
// funciona e no lugar dele se cair. Uma por vez, com folga, para não levar 429.
func (m *motor) cicloLeitura() {
	for {
		time.Sleep(150 * time.Millisecond)
		agora := time.Now()
		m.mu.Lock()
		// Folga entre leituras: 300 ms (para não levar 429); na primeira leitura de cada compra, 80 ms, para a
		// lista de disputas ficar pronta em 1 a 2 s em vez de ir aparecendo uma a uma.
		if m.token == "" || m.fase != "pronto" || agora.Sub(m.ultimoPedido) < 80*time.Millisecond {
			m.mu.Unlock()
			continue
		}
		tempoReal := m.tempoReal
		melhor, prioridade := "", -1
		var atraso time.Duration
		for _, chave := range m.ordem {
			c := m.compras[chave]
			if c == nil || agora.Before(c.esperar) {
				continue
			}
			robo := m.roboNaCompra(chave)
			emDisputa := m.compraEmDisputa(c)
			perto := robo && m.pertoDoFim(c, agora)
			var intervalo time.Duration
			pri := 0
			switch {
			case !c.lida && c.lidaEm.IsZero():
				intervalo, pri = 0, 3
			case m.tempoAcabou(c, agora):
				intervalo, pri = 3*time.Second, 2 // cronômetro zerou: confere se a disputa acabou
			case perto && !tempoReal:
				intervalo, pri = 500*time.Millisecond, 4
			case perto:
				// Segundos finais com o tempo real ligado: confere o item a cada 1 s mesmo assim (rede de segurança
				// se um aviso atrasar ou se perder justo na hora dos lances cruzados). (A prioridade 3 é só da
				// 1ª leitura de cada compra, que passa na frente de tudo.)
				intervalo, pri = time.Second, 4
			case robo && !tempoReal:
				intervalo, pri = 2*time.Second, 2
			case emDisputa && !tempoReal:
				intervalo, pri = 3*time.Second, 1
			case m.lanceProximo(c, agora):
				// Etapa de lances perto do fim, mesmo com o robô parado: lê a cada 10 s para a conexão com o
				// Compras.gov.br ficar aberta (o 1º lance ao ligar o robô sai sem abrir conexão nova) e os dados frescos.
				intervalo, pri = 10*time.Second, 1
			case robo:
				intervalo, pri = 15*time.Second, 1
			case emDisputa:
				intervalo, pri = 30*time.Second, 0
			default:
				intervalo, pri = 2*time.Minute, 0
			}
			d := agora.Sub(c.lidaEm) - intervalo
			if d < 0 {
				continue
			}
			if pri > prioridade || (pri == prioridade && d > atraso) {
				melhor, prioridade, atraso = chave, pri, d
			}
		}
		if melhor != "" && prioridade != 3 && agora.Sub(m.ultimoPedido) < 300*time.Millisecond {
			m.mu.Unlock()
			continue
		}
		if melhor == "" {
			if !m.listaEm.IsZero() && agora.Sub(m.listaEm) > 5*time.Minute && !m.buscandoLista {
				go m.atualizarLista()
			}
			m.mu.Unlock()
			continue
		}
		m.ultimoPedido = agora
		m.compras[melhor].lidaEm = agora
		m.mu.Unlock()
		go m.lerItens(melhor)
	}
}

// precisaCaptchaPronto: há item com robô ligado em fase de lances perto do fim (≤ 2,5 min, aleatório ou "não esperar").
// captchaParaAcomp: até quando (ms) deixar captchas prontos para o Acompanhamento (lendo a lista, abrindo uma
// compra): o próximo captcha é feito enquanto a página anterior ainda está chegando do Compras.gov.br.
var captchaParaAcomp atomic.Int64

func querCaptchaParaAcomp(d time.Duration) { captchaParaAcomp.Store(time.Now().Add(d).UnixMilli()) }

func (m *motor) precisaCaptchaPronto() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token == "" {
		return false
	}
	if time.Now().UnixMilli() < captchaParaAcomp.Load() {
		return true
	}
	agora := time.Now()
	for k, cfg := range m.config {
		if !cfg.Ligado {
			continue
		}
		compra, numTxt, ok := strings.Cut(k, ":")
		if !ok {
			continue
		}
		c := m.compras[compra]
		if c == nil {
			continue
		}
		n, _ := strconv.Atoi(numTxt)
		it := c.itens[n]
		if it == nil {
			continue
		}
		e := m.estadoAgora(it, agora)
		if !fasesDeLance[e.Fase] || e.Fase == "LF" || e.Situacao == "G" {
			continue
		}
		if e.Fase != "LA" || cfg.NaoAguardar || e.RestanteSeg == nil || *e.RestanteSeg <= 150 {
			return true
		}
	}
	// Mesmo com o robô parado: disputa nossa perto do fim. Ao ligar o robô, se ele precisar da classificação para
	// achar a melhor colocação, o captcha já está pronto (antes eram 1 a 3 s esperando um captcha novo).
	for _, c := range m.compras {
		if m.lanceProximo(c, agora) {
			return true
		}
	}
	return false
}

func (m *motor) compraEmDisputa(c *compraMotor) bool {
	for _, it := range c.itens {
		f := textoDe(it.bruto["fase"])
		if f != "E" && f != "" {
			return true
		}
	}
	return false
}

func (m *motor) pertoDoFim(c *compraMotor, agora time.Time) bool {
	for _, it := range c.itens {
		e := m.estadoAgora(it, agora)
		if e.Fase == "AL" || e.Fase == "DF" || e.Fase == "LF" || (e.Fase == "LA" && e.RestanteSeg != nil && *e.RestanteSeg <= segundosFinais+5) {
			return true
		}
	}
	return false
}

// reconhecerMeuLance (com m.mu travado): se o melhor lance do item é um valor que o robô acabou de mandar, ele é
// nosso — estamos ganhando, mesmo que o aviso do tempo real ainda mostre o nosso lance antigo.
func (m *motor) reconhecerMeuLance(k string, e *estadoItem, agora time.Time) {
	vivos := m.meusValores[k][:0]
	for _, v := range m.meusValores[k] {
		if agora.Sub(v.em) < 30*time.Second {
			vivos = append(vivos, v)
		}
	}
	m.meusValores[k] = vivos
	if e.Melhor == nil {
		return
	}
	for _, v := range vivos {
		if math.Abs(v.valor-*e.Melhor) < 0.00005 {
			if e.Nosso == nil || *e.Melhor < *e.Nosso {
				x := *e.Melhor
				e.Nosso = &x
			}
			e.Situacao = "G"
			return
		}
	}
}

// usarLanceAceito: nos 10 s depois de um lance nosso aceito, o "nosso lance" do item é no máximo esse valor (lances só
// descem; uma leitura com valor mais alto é anterior ao lance).
func usarLanceAceito(e *estadoItem, aceito valorEnviado, agora time.Time) {
	if aceito.em.IsZero() || agora.Sub(aceito.em) > 10*time.Second {
		return
	}
	if e.Nosso == nil || aceito.valor < *e.Nosso-1e-9 {
		v := aceito.valor
		e.Nosso = &v
	}
}

// ehMeuValor (com m.mu travado): o valor é de um lance que o robô mandou nos últimos 30 s.
func (m *motor) ehMeuValor(k string, v *float64) bool {
	if v == nil {
		return false
	}
	for _, x := range m.meusValores[k] {
		if time.Since(x.em) < 30*time.Second && math.Abs(x.valor-*v) < 0.00005 {
			return true
		}
	}
	return false
}

func (m *motor) esquecerMeuValor(k string, valor float64) {
	l := m.meusValores[k][:0]
	for _, v := range m.meusValores[k] {
		if math.Abs(v.valor-valor) >= 0.00005 {
			l = append(l, v)
		}
	}
	m.meusValores[k] = l
}

// ritmoClassificacao: de quanto em quanto tempo reler a classificação (cada leitura gasta um captcha).
//   - últimos 15 s da etapa aberta (ou 60 s com "não esperar"): 0,7 s — várias empresas dando lance ao mesmo tempo;
//   - aleatório / disputa final (qualquer segundo pode ser o último, mas pode durar minutos): 1 s;
//   - até 2 min do fim: 2 s;
//   - mais longe (ex.: "não esperar" com horas pela frente): 15 s. Antes eram 2 s o tempo todo — milhares de
//     leituras e captchas em poucas horas, disputando captcha com quem estava na reta final.
func ritmoClassificacao(e estadoItem, c *configItem) time.Duration {
	switch {
	case e.Fase == "LA" && e.RestanteSeg != nil && *e.RestanteSeg <= segundosFinais+1:
		// Últimos 10 s: na briga por colocação os concorrentes de trás só aparecem na classificação (o tempo real
		// só traz o 1º lugar). Disputa real de 13/11: um concorrente cobria o robô a cada 2–3 s; relendo a cada
		// 0,4 s o robô vê e responde mais cedo. É uma rajada curta (~25 leituras) e o pool de captchas aguenta.
		return 400 * time.Millisecond
	case e.Fase == "LA" && e.RestanteSeg != nil && retaFinal(e, c):
		return 700 * time.Millisecond
	case e.Fase != "LA" || e.RestanteSeg == nil:
		return time.Second
	case *e.RestanteSeg <= 120:
		return 2 * time.Second
	default:
		return 15 * time.Second
	}
}

// ehDispensa: a chave da compra tem a modalidade 06 (dispensa eletrônica: UASG 6 + modalidade 2 + número 5 + ano 4).
func ehDispensa(chave string) bool { return len(chave) == 17 && chave[6:8] == "06" }

// retaFinal: o item está nos segundos em que o robô dá lances (últimos 10 s + folga, aleatório, disputa final
// ou "não esperar" com o cronômetro perto do fim).
func retaFinal(e estadoItem, c *configItem) bool {
	if !fasesDeLance[e.Fase] || e.Fase == "LF" {
		return false
	}
	if e.Fase != "LA" || e.RestanteSeg == nil {
		return true
	}
	limite := float64(segundosFinais + 5)
	if c != nil && c.NaoAguardar {
		limite = 60
	}
	return *e.RestanteSeg <= limite
}

// itensPertoDoFim (com m.mu travado): itens com o robô ligado que vão precisar da classificação logo (etapa sem
// cronômetro fixo ou até 60 s do fim, ainda sem ganhar).
func (m *motor) itensPertoDoFim(agora time.Time) int {
	n := 0
	for k, cfg := range m.config {
		if !cfg.Ligado {
			continue
		}
		compra, numTxt, ok := strings.Cut(k, ":")
		if !ok {
			continue
		}
		c := m.compras[compra]
		if c == nil {
			continue
		}
		num, _ := strconv.Atoi(numTxt)
		it := c.itens[num]
		if it == nil {
			continue
		}
		e := m.estadoAgora(it, agora)
		if !fasesDeLance[e.Fase] || e.Fase == "LF" || e.Situacao == "G" {
			continue
		}
		if e.Fase != "LA" || e.RestanteSeg == nil || *e.RestanteSeg <= 60 || cfg.NaoAguardar {
			n++
		}
	}
	return n
}

// algumaRetaFinal (com m.mu travado): algum item com o robô ligado está na reta final.
func (m *motor) algumaRetaFinal(agora time.Time) bool {
	for k, cfg := range m.config {
		if !cfg.Ligado {
			continue
		}
		compra, numTxt, ok := strings.Cut(k, ":")
		if !ok {
			continue
		}
		c := m.compras[compra]
		if c == nil {
			continue
		}
		n, _ := strconv.Atoi(numTxt)
		if it := c.itens[n]; it != nil {
			cfg := cfg
			if retaFinal(m.estadoAgora(it, agora), &cfg) {
				return true
			}
		}
	}
	return false
}

// lanceProximo (com m.mu travado): item nosso em etapa de lances que ainda não estamos ganhando, perto do fim
// (≤ 2,5 min) ou em etapa sem cronômetro fixo (aleatório, disputa final). É quando a pessoa pode ligar o robô a
// qualquer momento: deixa captcha e conexão prontos para o 1º lance sair na hora.
func (m *motor) lanceProximo(c *compraMotor, agora time.Time) bool {
	for _, it := range c.itens {
		e := m.estadoAgora(it, agora)
		if !fasesDeLance[e.Fase] || e.Fase == "LF" || e.Situacao == "G" || e.Nosso == nil {
			continue
		}
		if e.Fase != "LA" || e.RestanteSeg == nil || *e.RestanteSeg <= 150 {
			return true
		}
	}
	return false
}

func (m *motor) tempoAcabou(c *compraMotor, agora time.Time) bool {
	for _, it := range c.itens {
		e := m.estadoAgora(it, agora)
		if e.Fase == "LA" && e.RestanteSeg != nil && *e.RestanteSeg <= 0 && agora.Sub(it.recebidoEm) > 2*time.Second {
			return true
		}
	}
	return false
}

func (m *motor) estadoAgora(it *itemMotor, agora time.Time) estadoItem {
	e := lerItem(it.bruto)
	// Só desconta o tempo desde a leitura quando veio "tempo restante" (a hora de término já é absoluta).
	if _, temRestante := it.bruto["tempoRestanteEmSegundos"]; temRestante && e.RestanteSeg != nil && !it.recebidoEm.IsZero() {
		r := *e.RestanteSeg - agora.Sub(it.recebidoEm).Seconds()
		if r < 0 {
			r = 0
		}
		e.RestanteSeg = &r
	}
	return e
}

// ---------- tempo real (STOMP) ----------

func (m *motor) enderecoTempoReal() string {
	base := strings.TrimRight(m.pt().cfg.Compras, "/")
	base = strings.Replace(strings.Replace(base, "https://", "wss://", 1), "http://", "ws://", 1)
	return base + "/comprasnet-websocket/socket/websocket"
}

func (m *motor) cicloTempoReal() {
	espera := 2 * time.Second
	for {
		m.mu.Lock()
		token, ua := m.token, m.userAgent
		pronto := m.fase == "pronto" || m.fase == "erro-lista"
		m.mu.Unlock()
		if token == "" || !pronto {
			time.Sleep(time.Second)
			continue
		}
		cab := map[string]string{"Origin": strings.TrimRight(m.pt().cfg.Compras, "/"), "User-Agent": ua}
		cli, err := conectarStomp(m.enderecoTempoReal(), cab, token)
		if err != nil {
			cli, err = conectarStomp(m.enderecoTempoReal(), cab, "Bearer "+token)
		}
		if err != nil {
			registrarLog("robô: tempo real indisponível (%v); seguindo por consultas", err)
			time.Sleep(espera)
			if espera < 30*time.Second {
				espera *= 2
			}
			continue
		}
		espera = 2 * time.Second
		registrarLog("robô: tempo real ligado")
		m.mu.Lock()
		m.stomp = cli
		m.tempoReal = true
		m.inscricoes = map[string]string{}
		for _, c := range m.compras {
			c.inscrita = false
		}
		m.mu.Unlock()
		m.inscreverTodas()
		m.receber(cli)
		m.mu.Lock()
		m.stomp, m.tempoReal = nil, false
		m.mu.Unlock()
		registrarLog("robô: tempo real caiu; reconectando")
		time.Sleep(time.Second)
	}
}

func (m *motor) inscreverTodas() {
	m.mu.Lock()
	cli, cnpj := m.stomp, m.cnpj
	var novas []*compraMotor
	for _, chave := range m.ordem {
		if c := m.compras[chave]; c != nil && !c.inscrita {
			c.inscrita = true
			novas = append(novas, c)
		}
	}
	m.mu.Unlock()
	if cli == nil {
		return
	}
	for _, c := range novas {
		destinos := []string{"/topic/compra/" + c.chave}
		if cnpj != "" {
			destinos = append(destinos, "/topic/disputa/fornec/"+c.chave+"/"+cnpj)
		}
		for _, d := range destinos {
			if _, err := cli.Inscrever(d); err == nil {
				m.mu.Lock()
				m.inscricoes[d] = c.chave
				m.mu.Unlock()
			}
		}
	}
}

func (m *motor) receber(cli *clienteStomp) {
	for {
		select {
		case <-cli.Fechado:
			return
		case q := <-cli.Mensagens:
			if q.Comando != "MESSAGE" {
				continue
			}
			m.tratarAviso(q, time.Now())
		}
	}
}

func listaJSON(corpo string) []map[string]any {
	var lista []map[string]any
	if json.Unmarshal([]byte(corpo), &lista) == nil {
		return lista
	}
	var um map[string]any
	if json.Unmarshal([]byte(corpo), &um) == nil {
		return []map[string]any{um}
	}
	return nil
}

func (m *motor) tratarAviso(q quadroStomp, agora time.Time) {
	destino := q.Cabecalhos["destination"]
	m.mu.Lock()
	chave := m.inscricoes[destino]
	c := m.compras[chave]
	if c == nil {
		m.mu.Unlock()
		return
	}
	var chaves []string
	switch q.Cabecalhos["classe"] {
	case "ItemDisputaRepresentation":
		for _, it := range listaJSON(q.Corpo) {
			if k := m.mesclar(c, it, agora); k != "" {
				chaves = append(chaves, k)
			}
		}
	case "ItemComAlteracaoContadoresRepresentation":
		for _, x := range listaJSON(q.Corpo) {
			if it, ok := x["item"].(map[string]any); ok {
				if k := m.mesclar(c, it, agora); k != "" {
					chaves = append(chaves, k)
				}
			}
		}
	case "CompraFaseExternaRepresentation":
		for _, x := range listaJSON(q.Corpo) {
			if c.info == nil {
				c.info = map[string]any{}
			}
			for k, v := range x {
				c.info[k] = v
			}
		}
	}
	m.mu.Unlock()
	// Responde na hora: decide e, se for o caso, envia o lance já neste aviso.
	for _, k := range chaves {
		m.avaliar(k)
	}
}

// ---------- o robô ----------

func (m *motor) cicloRobo() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		m.avaliarTodos()
	}
}

func (m *motor) avaliarTodos() {
	m.mu.Lock()
	var chaves []string
	for k, c := range m.config {
		if c.Ligado {
			chaves = append(chaves, k)
		}
	}
	m.mu.Unlock()
	for _, k := range chaves {
		m.avaliar(k)
	}
}

func (m *motor) avaliar(k string) {
	compra, numTxt, ok := strings.Cut(k, ":")
	if !ok {
		return
	}
	numero, _ := strconv.Atoi(numTxt)
	if numero < 0 {
		m.avaliarGrupo(compra, numero, k)
		return
	}
	agora := time.Now()
	m.mu.Lock()
	cfg, temCfg := m.config[k]
	c := m.compras[compra]
	if !temCfg || !cfg.Ligado || c == nil || m.token == "" {
		m.mu.Unlock()
		return
	}
	it := c.itens[numero]
	if it == nil {
		m.mu.Unlock()
		return
	}
	e := m.estadoAgora(it, agora)
	// Classificação lida há pouco: a regra usa para a melhor colocação. Lances só descem, então uma leitura de
	// alguns segundos atrás ainda serve (a regra junta o melhor lance atual, e a próxima leitura corrige o resto).
	r := m.ranking[k]
	// Na reta final a classificação vale 20 s; longe do fim (relida a cada 15 s, ou segurada pelo freio do 429)
	// vale até 3 min — o robô não fica travado em "lendo a classificação" sem precisar agir.
	validade := 20 * time.Second
	if !retaFinal(e, &cfg) {
		validade = 3 * time.Minute
	}
	if r != nil && !r.em.IsZero() && agora.Sub(r.em) < validade {
		e.Concorrentes = append([]float64{}, r.concorrentes...)
	}
	e.PassoNoConcorrente = m.passoConc[k]
	usarLanceAceito(&e, m.aceitos[k], agora)
	m.reconhecerMeuLance(k, &e, agora)
	// 4 casas decimais sozinho quando o edital ou os lances pedem (a caixinha deu lugar ao "Ganhar tempo").
	if !cfg.QuatroCasas && precisaQuatroCasas(e) {
		cfg.QuatroCasas = true
	}
	// Ganhar tempo: só em pregão (na dispensa o período de lances não é prorrogado) e uma vez por rodada do
	// cronômetro — libera de novo só depois de ver o cronômetro reiniciar (acima dos 10 s finais).
	if e.Fase == "LA" && e.RestanteSeg != nil && *e.RestanteSeg > segundosFinais+3 {
		m.tempoArmado[k] = true
	}
	e.PodeGanharTempo = m.tempoArmado[k] && !ehDispensa(compra)
	e.PassosExtraGanharTempo = m.passosGT[k]
	if ehDispensa(compra) {
		cfg.GanharTempo = false // na dispensa o período de lances não é prorrogado: ganhar tempo só baixaria o preço
	}
	// Aberto-fechado: lance não prorroga a etapa aberta (sem "ganhar tempo"); sem "Lutar pelo 1º lugar" o robô
	// fica até 5% atrás do 1º para ir à etapa fechada.
	e.AbertoFechado = m.abertoFechado(compra)
	d := decidir(e, &cfg)
	marcarDecisao(k, d)
	// Mantém a classificação em dia sempre que não dá para ser 1º acima do mínimo, já antes dos 10 s finais,
	// para o lance sair na hora certa e no valor certo (nunca o mínimo às cegas).
	// Com o freio do 429 ligado, só a reta final relê a classificação.
	if intervalo := intervaloClassificacao(e, &cfg, d, r != nil && !r.em.IsZero()); intervalo > 0 && (!freado() || retaFinal(e, &cfg)) {
		m.pedirClassificacao(compra, numero, k, intervalo)
	}
	if !d.Enviar {
		if m.mensagens[k].Texto != d.Motivo {
			m.mensagens[k] = mensagemItem{Texto: d.Motivo}
		}
		m.mu.Unlock()
		return
	}
	// Um lance por vez por item; na etapa fechada, um só.
	if d.Tipo == "fechada" && m.fechadaOK[k] {
		m.mu.Unlock()
		return
	}
	if agora.Before(m.enviando[k]) {
		// Lance a caminho há mais de 0,6 s na reta final (o normal é ~0,1 s: o Compras.gov.br está demorando) e a regra
		// já quer um valor MENOR: manda também. Lances só descem, então o mais baixo vale; se o outro chegar
		// depois, o Compras só o recusa ("menor que o seu último lance"). Antes o robô ficava até 5 s parado.
		desde, aCaminho := m.enviandoDesde[k]
		if !aCaminho || !retaFinal(e, &cfg) || agora.Sub(desde) < 600*time.Millisecond || !(d.Valor < m.enviandoValor[k]-1e-9) {
			m.mu.Unlock()
			return
		}
		marcarRobo("%s: lance anterior sem resposta há %d ms; enviando o valor menor mesmo assim", rotuloItem(k), agora.Sub(desde).Milliseconds())
	}
	m.enviando[k] = agora.Add(5 * time.Second)
	m.enviandoDesde[k], m.enviandoValor[k] = agora, d.Valor
	if d.Tipo == "ganhar-tempo" {
		m.tempoArmado[k] = false
	}
	m.meusValores[k] = append(m.meusValores[k], valorEnviado{d.Valor, agora})
	reacao := agora.Sub(it.atualizadoEm).Milliseconds()
	m.mensagens[k] = mensagemItem{Texto: "Enviando " + reaisTexto(d.Valor, cfg.QuatroCasas) + "…"}
	m.mu.Unlock()
	marcarRoboT("enviando", 0, "%s: enviando lance %s (%s)", rotuloItem(k), reaisTexto(d.Valor, cfg.QuatroCasas), d.Tipo)
	go m.enviarLance(c.chave, numero, k, d, e.Fase, cfg.QuatroCasas, reacao)
}

func (m *motor) enviarLance(compra string, numero int, k string, d decisao, fase string, quatro bool, reacao int64) {
	inicio := time.Now()
	caminhoLance := fmt.Sprintf("/comprasnet-disputa/v1/compras/%s/itens/%d/lances", url.PathEscape(compra), numero)
	corpoLance := map[string]any{"valorInformado": d.Valor, "faseItem": fase}
	status, dados, err := m.pedir("POST", caminhoLance, corpoLance)
	if err == nil && status == 401 {
		// Sessão vencida bem na hora do lance: renova e manda de novo na hora (antes ia como recusado e esperava a
		// próxima volta).
		if s := m.pt().sessaoLogada(false); s != nil {
			m.renovarToken(s)
			status, dados, err = m.pedir("POST", caminhoLance, corpoLance)
		}
	}
	ok := err == nil && status >= 200 && status < 300
	msg := ""
	switch {
	case err != nil:
		msg = err.Error()
	case !ok:
		msg = mensagemErro(dados)
		if msg == "" {
			msg = fmt.Sprintf("erro %d", status)
		}
	}
	registrarLog("robô: lance compra %s item %d valor %.4f -> %d em %d ms (%s) %s", compra, numero, d.Valor, status, time.Since(inicio).Milliseconds(), d.Tipo, msg)
	ligou := ""
	if ms := desdeLigar(k); ms >= 0 {
		ligou = fmt.Sprintf(", %d ms desde ligar o robô", ms)
	}
	resultado := "aceito"
	if !ok {
		resultado = "RECUSADO: " + msg
	}
	tipoEv := "lance-ok"
	if !ok {
		tipoEv = "lance-recusado"
	}
	marcarRoboT(tipoEv, time.Since(inicio).Milliseconds(), "%s: lance %s %s (%d, %s) — pedido ao Compras.gov.br %d ms, %d ms desde o último aviso do item%s", rotuloItem(k), reaisTexto(d.Valor, quatro), resultado, status, d.Tipo, time.Since(inicio).Milliseconds(), reacao+time.Since(inicio).Milliseconds(), ligou)
	agora := time.Now()
	m.mu.Lock()
	m.seqLance++
	reg := registroLance{ID: m.seqLance, Compra: compra, Item: numero, Valor: d.Valor, OK: ok, Mensagem: msg, Em: agora.UnixMilli(), ReacaoMs: reacao + agora.Sub(inicio).Milliseconds(), PedidoMs: agora.Sub(inicio).Milliseconds(), Posicao: d.Posicao, Tipo: d.Tipo}
	m.ultimos[chaveItem(compra, numero)] = reg
	// Os 3 últimos lances de cada item (o mais novo primeiro), para a tela mostrar o que o robô fez.
	rec := append([]registroLance{reg}, m.recentes[chaveItem(compra, numero)]...)
	if len(rec) > 3 {
		rec = rec[:3]
	}
	m.recentes[chaveItem(compra, numero)] = rec
	m.lances = append(m.lances, reg)
	if ok {
		m.ultimo = &reg
	}
	if len(m.lances) > 500 {
		m.lances = m.lances[len(m.lances)-500:]
	}
	if ok {
		if d.Tipo == "fechada" {
			m.fechadaOK[k] = true
		}
		m.mensagens[k] = mensagemItem{Texto: "Lance de " + reaisTexto(d.Valor, quatro) + " enviado"}
		// O Compras.gov.br aceitou: já conta o lance (o aviso do tempo real confirma logo em seguida).
		if c := m.compras[compra]; c != nil {
			if it := c.itens[numero]; it != nil {
				v := map[string]any{"valorCalculado": d.Valor, "valorInformado": d.Valor}
				it.bruto["melhorValorFornecedor"] = v
				if melhor := valorDe(it.bruto["melhorValorGeral"]); melhor == nil || d.Valor < *melhor {
					it.bruto["melhorValorGeral"] = v
					it.bruto["situacaoParticipanteDisputa"] = "G"
				}
			}
			for _, it := range listaJSON(string(dados)) {
				m.mesclar(c, it, agora)
			}
		}
		m.aceitos[k] = valorEnviado{d.Valor, agora}
		// Já contamos o lance aceito: o próximo só sai se alguém cobrir (sem esperar nada).
		m.enviando[k] = time.Time{}
		delete(m.enviandoDesde, k)
		m.recusas[k] = 0
		if d.Tipo == "ganhar-tempo" {
			m.passosGT[k] = 0
		}
		// Disputando colocação: relê a classificação logo depois do lance (a próxima decisão sai com ela fresca).
		if d.Tipo == "colocacao" {
			if r := m.ranking[k]; r != nil {
				r.pedidaEm = time.Time{}
			}
		}
	} else {
		m.mensagens[k] = mensagemItem{Texto: "Lance recusado: " + msg, Erro: true}
		// Recusado pelo intervalo mínimo ao cobrir um concorrente: daqui em diante aplica o intervalo também
		// sobre o lance dele.
		if d.Tipo == "colocacao" && strings.Contains(strings.ToLower(msg), "interval") {
			m.passoConc[k] = true
		}
		// Recusado (na reta final é comum: dois lances no mesmo instante, valor igual a outro, o melhor mudou):
		// tenta de novo logo, com o item relido. 150 ms, 300, 600… até 2 s se continuar recusando (não martela o
		// Compras com o mesmo erro). Antes eram sempre 700 ms parado.
		m.esquecerMeuValor(k, d.Valor) // recusado: esse valor não é nosso (pode ser de um concorrente)
		if d.Tipo == "ganhar-tempo" {
			m.tempoArmado[k] = true // não saiu: pode tentar de novo nesta rodada,
			if m.passosGT[k] < 5 {  // um intervalo mais abaixo (o valor pode ser igual ao de outra empresa)
				m.passosGT[k]++
			}
		}
		m.recusas[k]++
		espera := time.Duration(150<<min(m.recusas[k]-1, 4)) * time.Millisecond
		if espera > 2*time.Second {
			espera = 2 * time.Second
		}
		m.enviando[k] = agora.Add(espera)
		delete(m.enviandoDesde, k)
		if c := m.compras[compra]; c != nil {
			c.lidaEm = agora // a releitura vai já, abaixo (sem esperar a fila de leituras)
		}
		marcarRobo("%s: lance recusado (%d seguido(s)); relendo o item e tentando de novo em %d ms", rotuloItem(k), m.recusas[k], espera.Milliseconds())
	}
	m.mu.Unlock()
	if ok {
		m.avaliar(k)
	} else {
		go func() {
			m.lerItens(compra)
			m.avaliar(k)
		}()
	}
}

// ---------- fim da disputa: em que posição ficamos ----------

type resultadoDisputa struct {
	Compra    string   `json:"compra"`
	Item      int      `json:"item"`
	Descricao string   `json:"descricao"`
	Posicao   int      `json:"posicao"` // 0 = não deu para saber
	Total     int      `json:"total"`
	Nosso     *float64 `json:"nosso"`
	Primeiro  *float64 `json:"primeiro"`
	Robo      bool     `json:"robo"`
	Em        int64    `json:"em"`
}

// fimDaDisputa (com m.mu travado): a etapa do item acabou; lê a classificação final em segundo plano.
func (m *motor) fimDaDisputa(compra string, numero int) {
	k := chaveItem(compra, numero)
	if m.fimVisto[k] {
		return
	}
	c := m.compras[compra]
	if c == nil || c.itens[numero] == nil {
		return
	}
	e := lerItem(c.itens[numero].bruto)
	if e.Nosso == nil { // sem proposta nossa neste item
		return
	}
	m.fimVisto[k] = true
	robo := m.config[k].Ligado
	go func() {
		time.Sleep(1500 * time.Millisecond) // o último lance assenta no Compras.gov.br
		r := resultadoDisputa{Compra: compra, Item: numero, Descricao: e.Descricao, Nosso: e.Nosso, Primeiro: e.Melhor, Robo: robo, Em: time.Now().UnixMilli()}
		if ci, err := m.lerClassificacao(compra, numero); err == nil && len(ci.todos) > 0 {
			m.mu.Lock()
			r.Total = len(ci.todos)
			for i, p := range ci.todos {
				if p.Nosso {
					r.Posicao = i + 1
					v := p.Valor
					r.Nosso = &v
				}
			}
			v := ci.todos[0].Valor
			r.Primeiro = &v
			m.mu.Unlock()
		} else if e.Situacao == "G" {
			r.Posicao = 1
		}
		m.mu.Lock()
		m.resultados = append(m.resultados, r)
		if len(m.resultados) > 60 {
			m.resultados = m.resultados[len(m.resultados)-60:]
		}
		m.mu.Unlock()
		registrarLog("robô: disputa encerrada compra %s item %d: posição %d de %d", mascararNumeros(compra), numero, r.Posicao, r.Total)
		salvarRelatorioDisputa(rotuloItem(k), r)
	}()
}

// carregarEnumsRodada: nomes das situações do fornecedor na rodada (convocado para a etapa fechada etc.).
func (m *motor) carregarEnumsRodada() {
	status, dados, err := m.pedir("GET", "/comprasnet-disputa/v1/enums", nil)
	if err != nil || status != 200 {
		return
	}
	var lista []struct {
		Name   string `json:"name"`
		Values []struct {
			Value    any    `json:"value"`
			EnumName string `json:"enumName"`
		} `json:"values"`
	}
	if json.Unmarshal(dados, &lista) != nil {
		return
	}
	mapa := map[string]string{}
	for _, e := range lista {
		if e.Name != "SituacaoParticipacaoFaseDisputaEnum" {
			continue
		}
		for _, v := range e.Values {
			mapa[textoDe(v.Value)] = v.EnumName
		}
	}
	if len(mapa) > 0 {
		m.mu.Lock()
		m.enumsRodada = mapa
		m.mu.Unlock()
	}
}

// LanceManual: lance digitado pela pessoa (etapa fechada), registrado como os do robô.
func (m *motor) LanceManual(compra string, numero int, valor float64, fase string) mapa {
	k := chaveItem(compra, numero)
	m.enviarLance(compra, numero, k, decisao{Enviar: true, Tipo: "fechada", Valor: valor}, fase, false, 0)
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.ultimos[k]
	if !r.OK {
		return mapa{"ok": false, "mensagem": r.Mensagem}
	}
	return mapa{"ok": true}
}

// ---------- painel para a página ----------

func (m *motor) Painel() any {
	agora := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	compras := []map[string]any{}
	for _, chave := range m.ordem {
		c := m.compras[chave]
		if c == nil {
			continue
		}
		numeros := make([]int, 0, len(c.itens))
		for n := range c.itens {
			numeros = append(numeros, n)
		}
		sort.Ints(numeros)
		itens := []map[string]any{}
		for _, n := range numeros {
			it := c.itens[n]
			copia := make(map[string]any, len(it.bruto)+2)
			for k, v := range it.bruto {
				copia[k] = v
			}
			e := m.estadoAgora(it, agora)
			if e.RestanteSeg != nil {
				copia["tempoRestanteEmSegundos"] = *e.RestanteSeg
			}
			if n < 0 && len(c.subitens[n]) > 0 {
				if c.semQuantidade(n) {
					// A tela também precisa da quantidade (total do grupo e mínimo do grupo), mesmo com o robô parado.
					nums := make([]int, 0, len(c.subitens[n]))
					for sn := range c.subitens[n] {
						nums = append(nums, sn)
					}
					sort.Ints(nums)
					c.deduzirQuantidadesGrupo(n, nums, e)
				}
				copia["subitens"] = subitensPainel(c, n, e.Fase)
			}
			if e.Situacao != "" {
				copia["situacaoParticipanteDisputa"] = e.Situacao
			}
			if e.FimEm != nil {
				copia["fimEm"] = e.FimEm.Add(-desvioRelogio()).UnixMilli() // no relógio do computador (para a tela)
			}
			// Colocação pela última classificação lida (melhor lance de cada participante).
			if r := m.ranking[chaveItem(chave, n)]; r != nil && len(r.todos) > 0 {
				pos := 0
				for i, p := range r.todos {
					if p.Nosso {
						pos = i + 1
					}
				}
				copia["classificacaoRobo"] = mapa{"posicao": pos, "total": len(r.todos), "em": r.em.UnixMilli()}
			}
			itens = append(itens, copia)
		}
		compras = append(compras, map[string]any{
			"chave": chave, "info": c.info, "lida": c.lida, "emDisputa": m.compraEmDisputa(c), "erro": c.erro, "itens": itens,
		})
	}
	lances := append([]registroLance(nil), m.lances...)
	if len(lances) > 100 {
		lances = lances[len(lances)-100:]
	}
	mensagens := make(map[string]mensagemItem, len(m.mensagens))
	for k, v := range m.mensagens {
		mensagens[k] = v
	}
	return mapa{
		"versao": versao, "fase": m.fase, "aviso": m.aviso, "conectado": m.token != "", "tempoReal": m.tempoReal,
		"direto": !agora.Before(m.diretoAte), "descartadas": m.descartadas, "listaEm": m.listaEm.UnixMilli(),
		"compras": compras, "mensagens": mensagens, "lances": lances, "ultimoLance": m.ultimo, "agora": agora.UnixMilli(), "ultimosPorItem": m.ultimos, "recentesPorItem": m.recentes,
		"resultados": m.resultados, "enumsRodada": m.enumsRodada,
	}
}

func (m *motor) ConfirmarLances(ids []int64) {
	apagar := map[int64]bool{}
	for _, id := range ids {
		apagar[id] = true
	}
	m.mu.Lock()
	resto := m.lances[:0]
	for _, l := range m.lances {
		if !apagar[l.ID] {
			resto = append(resto, l)
		}
	}
	m.lances = resto
	m.mu.Unlock()
}

// comprasEmDisputaDoAcompanhamento: participações em andamento na etapa Disputa, no formato da lista do robô.
func (m *motor) comprasEmDisputaDoAcompanhamento() []map[string]any {
	a := &m.acomp
	a.mu.Lock()
	bruto := a.andamento
	a.mu.Unlock()
	var saida []map[string]any
	for _, x := range listaDe(bruto) {
		c, _ := x["compra"].(map[string]any)
		if c == nil {
			c = x
		}
		fase := textoDe(numeroInteiro(c["faseCompraFaseExterna"]))
		if fase != "3" && fase != "99" {
			continue
		}
		k := chaveDaParticipacao(x)
		if k == "" {
			continue
		}
		info := map[string]any{"legadoAsp": legadoDaParticipacao(x)}
		for chave, v := range c {
			info[chave] = v
		}
		info["chaveCompra"] = k
		// A participação não traz modalidade/número/ano: saem da chave (UASG 6 + modalidade 2 + número 5 + ano 4).
		if _, ok := info["modalidade"]; !ok && len(k) == 17 {
			mod, _ := strconv.Atoi(k[6:8])
			num, _ := strconv.Atoi(k[8:13])
			info["modalidade"] = float64(mod)
			info["numeroCompra"] = float64(num)
			info["anoCompra"] = k[13:]
		}
		saida = append(saida, info)
	}
	return saida
}

// ---------- classificação do item (melhor lance de cada participante) ----------

type posicaoClassificacao struct {
	Valor float64 `json:"valor"`
	Nosso bool    `json:"nosso"`
}

type classificacaoItem struct {
	concorrentes []float64
	todos        []posicaoClassificacao
	melhor       float64 // melhor lance do item quando a classificação foi lida
	em           time.Time
	pedidaEm     time.Time
	buscando     bool
	erro         string
}

// intervaloClassificacao: de quanto em quanto tempo reler a classificação do item (0 = não precisa agora).
func intervaloClassificacao(e estadoItem, c *configItem, d decisao, temLeitura bool) time.Duration {
	if c.GanharTempo && e.Fase == "LA" {
		return 0 // ganhando tempo o robô não cobre ninguém: não precisa da classificação (poupa captcha por horas)
	}
	if !fasesDeLance[e.Fase] || e.Fase == "LF" || e.Situacao == "G" || e.Nosso == nil || c.Minimo == nil || e.Melhor == nil {
		return 0
	}
	if d.Tipo == "precisa-classificacao" {
		if !temLeitura {
			return 700 * time.Millisecond
		}
		return min(ritmoClassificacao(e, c), 1200*time.Millisecond)
	}
	// Dá para ser 1º acima do mínimo? Então a classificação não muda a decisão.
	q := c.QuatroCasas
	minimo := arredondarAcima(*c.Minimo, q)
	if arredondarAbaixo(*e.Melhor-passoMinimo(*e.Melhor, e, q), q) >= minimo || *e.Nosso <= minimo {
		return 0
	}
	perto := c.NaoAguardar || e.Fase != "LA" || e.RestanteSeg == nil || *e.RestanteSeg <= 45
	if !perto {
		return 0
	}
	return ritmoClassificacao(e, c)
}

// pedirClassificacao lê a classificação em segundo plano (no máximo uma vez a cada "intervalo" por item) e reavalia.
func (m *motor) pedirClassificacao(compra string, numero int, k string, intervalo time.Duration) {
	r := m.ranking[k]
	if r == nil {
		r = &classificacaoItem{}
		m.ranking[k] = r
	}
	if r.buscando || time.Since(r.pedidaEm) < intervalo {
		return
	}
	// No máximo 2 leituras da classificação ao mesmo tempo (todos os itens juntos). Mais que isso só formava fila
	// esperando captcha e cada leitura chegava velha; com o limite, o item volta na próxima avaliação (0,1 s).
	if m.classifEmAndamento >= 2 {
		return
	}
	m.classifEmAndamento++
	r.buscando, r.pedidaEm = true, time.Now()
	go func() {
		prontos := captchasProntos()
		inicio := time.Now()
		ci, err := m.lerClassificacao(compra, numero)
		if err != nil {
			marcarRobo("%s: classificação falhou em %d ms (captchas prontos antes: %d): %v", rotuloItem(k), time.Since(inicio).Milliseconds(), prontos, err)
		} else {
			m.mu.Lock()
			resumo := fmt.Sprint(ci.concorrentes)
			n := len(ci.concorrentes)
			posicao := ""
			for i, p := range ci.todos {
				if p.Nosso {
					posicao = fmt.Sprintf(", você em %dº de %d", i+1, len(ci.todos))
				}
			}
			m.mu.Unlock()
			// Só registra quando a classificação mudou, demorou ou faltou captcha pronto (as leituras iguais, a cada
			// segundo, enchiam o diagnóstico e escondiam o que importa).
			if mudouClassificacao(k, resumo+posicao) || time.Since(inicio) > 400*time.Millisecond || prontos == 0 {
				marcarRoboT("classif", time.Since(inicio).Milliseconds(), "%s: classificação lida em %d ms (captchas prontos antes: %d, %d concorrente(s)%s)", rotuloItem(k), time.Since(inicio).Milliseconds(), prontos, n, posicao)
			}
		}
		m.mu.Lock()
		m.classifEmAndamento--
		m.mu.Unlock()
		m.avaliar(k)
	}()
}

func valorDoLance(o map[string]any) *float64 {
	for _, k := range []string{"valorInformado", "valorCalculado", "valor", "melhorValor", "valorLance", "melhorLance"} {
		if v := valorDe(o[k]); v != nil {
			return v
		}
	}
	return nil
}

// lerClassificacao: melhor lance de cada participante no item (a mesma lista de "melhores lances" da sala).
func (m *motor) lerClassificacao(compra string, numero int) (*classificacaoItem, error) {
	k := chaveItem(compra, numero)
	caminho := fmt.Sprintf("/comprasnet-disputa/v1/compras/%s/itens/%d/lances/por-participante", url.PathEscape(compra), numero)
	r, err := m.consultarDireto("GET", caminho, "tamanhoPagina=100&pagina=0", true, nil, "")
	m.mu.Lock()
	defer m.mu.Unlock()
	ci := m.ranking[k]
	if ci == nil {
		ci = &classificacaoItem{}
		m.ranking[k] = ci
	}
	ci.buscando = false
	if err == nil && !okHTTP(r.Status) {
		err = fmt.Errorf("o Compras.gov.br respondeu %d: %s", r.Status, mensagemErro(r.Corpo))
	}
	if err != nil {
		ci.erro = err.Error()
		registrarLog("robô: classificação do item %d da compra %s: %v", numero, mascararNumeros(compra), err)
		return ci, err
	}
	var nosso *float64
	var melhor *float64
	if c := m.compras[compra]; c != nil {
		if it := c.itens[numero]; it != nil {
			e := lerItem(it.bruto)
			nosso, melhor = e.Nosso, e.Melhor
		}
	}
	todos := []posicaoClassificacao{}
	achouNosso := false
	for _, bruto := range listaQualquer(r.Corpo) {
		var o map[string]any
		if json.Unmarshal(bruto, &o) != nil {
			continue
		}
		if o["excluido"] == true { // lance excluído pelo pregoeiro: não conta
			continue
		}
		v := valorDoLance(o)
		if v == nil {
			continue
		}
		part, _ := o["participante"].(map[string]any)
		ident := soDigitos(textoDe(firstNonNil(o["identificacaoParticipante"], o["identificacao"], func() any {
			if part != nil {
				return part["identificacao"]
			}
			return nil
		}())))
		meu := (m.cnpj != "" && ident == soDigitos(m.cnpj)) || o["proprio"] == true || o["lanceProprio"] == true || o["meuLance"] == true || o["participanteLogado"] == true
		if meu {
			achouNosso = true
		}
		todos = append(todos, posicaoClassificacao{Valor: *v, Nosso: meu})
	}
	// Sem identificação na lista: o nosso é o de valor igual ao nosso lance atual.
	if !achouNosso && nosso != nil {
		for i := range todos {
			if math.Abs(todos[i].Valor-*nosso) < 0.00005 {
				todos[i].Nosso = true
				break
			}
		}
	}
	sort.SliceStable(todos, func(i, j int) bool { return todos[i].Valor < todos[j].Valor })
	conc := []float64{}
	for _, p := range todos {
		if !p.Nosso {
			conc = append(conc, p.Valor)
		}
	}
	ci.todos, ci.concorrentes, ci.em, ci.erro = todos, conc, time.Now(), ""
	if melhor != nil {
		ci.melhor = *melhor
	}
	return ci, nil
}

// Classificacao para o botão "Classificação" da página Disputas (lê na hora).
func (m *motor) Classificacao(compra string, numero int) any {
	ci, err := m.lerClassificacao(compra, numero)
	if err != nil {
		return mapa{"erro": "Não consegui a classificação agora: " + err.Error()}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return mapa{"posicoes": ci.todos, "em": ci.em.UnixMilli()}
}

// algumRoboLigado: algum item com o robô de lances ligado (aí a sala de disputa tem prioridade).
func (m *motor) algumRoboLigado() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.config {
		if c.Ligado {
			return true
		}
	}
	return false
}
