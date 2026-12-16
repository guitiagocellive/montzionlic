// Conversa com o aplicativo Montzion para Windows e Mac (a "ponte" do robô).
// O aplicativo abre o navegador com a plataforma e uma janela do Compras.gov.br onde a pessoa entra com o gov.br.
// Ele coloca a função window.montzionRobo nesta página: por ela pedimos a lista de disputas, os itens e os lances,
// e ele responde chamando window.__montzionRoboResposta. Nada disso passa pelo servidor da plataforma.

import type { PainelAcompanhamento } from "../../shared/acompanhamento";

declare global {
  interface Window {
    montzionRobo?: (mensagem: string) => void;
    __montzionRoboResposta?: (id: number, dados: unknown) => void;
    /** Colocado pela janela própria do aplicativo (versão 2.0.2 em diante). sistema: "mac" no Mac (3.1.50+); sem ele, Windows. */
    montzionApp?: { versao: string; janelaPropria: boolean; sistema?: string };
  }
}

type Pendente = { ok: (v: unknown) => void; erro: (e: Error) => void; timer: ReturnType<typeof setTimeout> };

let proximo = 1;
const pendentes = new Map<number, Pendente>();

function instalarResposta() {
  window.__montzionRoboResposta = (id, dados) => {
    const p = pendentes.get(id);
    if (!p) return;
    pendentes.delete(id);
    clearTimeout(p.timer);
    const d = dados as { erro?: string } | null;
    if (d && typeof d === "object" && typeof d.erro === "string") p.erro(new Error(d.erro));
    else p.ok(dados);
  };
}

/** Está dentro do aplicativo Montzion (janela própria), mesmo que o robô ainda esteja ligando. */
export const noAplicativo = () => typeof window !== "undefined" && !!window.montzionApp;

/** Computador Mac (não iPhone/iPad). */
export const noMac = () => typeof navigator !== "undefined" && /Macintosh|Mac OS X/i.test(navigator.userAgent) && navigator.maxTouchPoints < 2;

/** Computador (Mac ou Windows), não celular/tablet. */
export const noComputador = () =>
  typeof navigator !== "undefined" && /Macintosh|Mac OS X|Windows/i.test(navigator.userAgent) && !/iPhone|iPad|Android|Mobile/i.test(navigator.userAgent) && navigator.maxTouchPoints < 2;

/**
 * Janela do atalho do site instalado pelo Chrome/Edge ("Instalar Montzion"): tem o mesmo nome e ícone do aplicativo,
 * mas é só o site, sem o robô. No computador isso confunde: a pessoa acha que abriu o aplicativo.
 */
export const noAtalhoDoSite = () =>
  typeof window !== "undefined" && !noAplicativo() && noComputador() && !!window.matchMedia?.("(display-mode: standalone)").matches;

export const temPonte = () => typeof window !== "undefined" && typeof window.montzionRobo === "function";

export function chamar<T>(tipo: string, dados: Record<string, unknown> = {}, tempoMs = 20_000): Promise<T> {
  if (!temPonte()) return Promise.reject(new Error("Abra a plataforma pelo aplicativo Montzion (Windows ou Mac) para usar o robô."));
  instalarResposta();
  const id = proximo++;
  return new Promise<T>((ok, erro) => {
    const timer = setTimeout(() => {
      pendentes.delete(id);
      erro(new Error("O aplicativo não respondeu a tempo."));
    }, tempoMs);
    pendentes.set(id, { ok: ok as (v: unknown) => void, erro, timer });
    window.montzionRobo!(JSON.stringify({ id, tipo, ...dados }));
  });
}

export interface PedidoFornecedor {
  metodo?: "GET" | "POST" | "PUT" | "DELETE";
  caminho?: string;
  query?: string;
  captcha?: boolean;
  corpo?: unknown;
  arquivo?: { nome: string; tipo: string; base64: string };
  baixar?: boolean;
  url?: string;
}

export interface RespostaFornecedor {
  status: number;
  dados?: unknown;
  texto?: string;
  mensagem?: string;
  cabecalhos?: Record<string, string>;
  nome?: string;
  tipo?: string;
  base64?: string;
}

export interface EstadoPonte {
  conectado: boolean; // logado no Compras.gov.br
  janela: boolean; // a janela do Compras.gov.br está aberta
  portal?: boolean; // já entrou na Área de Trabalho do Fornecedor, mas ainda não na sala de disputa
  versao?: string;
}

export interface RespostaLance {
  ok: boolean;
  status: number;
  mensagem?: string;
}

/** O que o motor do robô (dentro do aplicativo) está vendo agora. */
export interface PainelRobo {
  versao: string;
  fase: "sem-login" | "aguardando-login" | "entrando" | "buscando" | "pronto" | "erro-lista";
  aviso: string;
  conectado: boolean;
  tempoReal: boolean;
  direto: boolean;
  descartadas: number;
  listaEm: number;
  agora: number;
  compras: { chave: string; info: Record<string, unknown>; lida: boolean; emDisputa: boolean; erro: string; itens: Record<string, unknown>[] }[];
  mensagens: Record<string, { texto: string; erro?: boolean }>;
  lances: { id: number; compra: string; item: number; valor: number; ok: boolean; mensagem: string; em: number; reacaoMs: number }[];
  ultimoLance: { valor: number; em: number; reacaoMs: number } | null;
  /** Último lance enviado em cada item ("compra:item"), com a resposta do Compras.gov.br. */
  ultimosPorItem?: Record<string, { valor: number; ok: boolean; mensagem: string; em: number }>;
  /** Disputas que acabaram: em que posição ficamos em cada item. */
  resultados?: { compra: string; item: number; descricao: string; posicao: number; total: number; nosso: number | null; primeiro: number | null; robo: boolean; em: number }[];
  /** Situação do fornecedor na rodada: código → nome (CONVOCADO, PARTICIPANTE_NAO_CONVOCADO_FASE_FECHADA...). */
  enumsRodada?: Record<string, string> | null;
  /** Os 3 últimos lances de cada item, o mais novo primeiro (posicao = colocação que o lance buscava). */
  recentesPorItem?: Record<string, { valor: number; ok: boolean; mensagem: string; em: number; posicao?: number; tipo?: string }[]>;
}

let modosDasCompras: Record<string, string> = {};

export const ponte = {
  estado: () => chamar<EstadoPonte & { motor?: boolean; fase?: string; aviso?: string }>("estado", {}, 8_000),
  /** Abre a janela de login do gov.br (mostrar = abre mesmo se já estiver logado). */
  entrar: (mostrar = false) => chamar<{ ok: boolean; jaLogado?: boolean }>("entrar", { atualizar: mostrar }),
  /** Mede a leitura das participações com páginas de 10, 25, 50 e 100 (com a sessão da pessoa) e passa a usar o melhor tamanho. */
  relatorios: () => chamar<{ relatorios?: RelatorioDisputa[] }>("relatorios", {}, 10_000),
  relatorio: (relatorio: string) => chamar<{ texto?: string; erro?: string }>("relatorio", { relatorio }, 10_000),
  testarRobo: () => chamar<ResultadoTesteRobo & { erro?: string }>("testarRobo", {}, 120_000),
  testarLeitura: () => chamar<ResultadoTesteLeitura & { erro?: string }>("testarLeitura", {}, 180_000),
  /** Abre a página de login do gov.br de novo na janela do Compras (quando ela travou, deu erro ou ficou em branco). */
  recarregarLogin: () => chamar<{ ok: boolean }>("recarregar", {}),
  painel: () => chamar<PainelRobo>("painel", {}, 5_000),
  /** Configuração dos itens; vai junto o modo de disputa de cada compra (definirModos). */
  configurar: (config: Record<string, unknown>) => chamar<{ ok: boolean }>("configurar", { config, modos: modosDasCompras, enviadoEm: Date.now() }, 5_000),
  /** Modo de disputa por compra ("aberto", "aberto-fechado"…), lido nos dados abertos: o robô usa no aberto-fechado. */
  definirModos: (modos: Record<string, string>) => {
    modosDasCompras = { ...modosDasCompras, ...modos };
  },
  confirmar: (ids: number[]) => chamar<{ ok: boolean }>("confirmar", { ids }, 5_000),
  atualizar: () => chamar<{ ok: boolean }>("atualizar", {}, 5_000),
  /** Atualiza o próprio aplicativo (3.1.61+): baixa, confere, troca a versão e reabre. */
  atualizarApp: () => chamar<{ ok?: boolean; versao?: string }>("atualizarApp", {}, 600_000),
  /** Últimas linhas do registro do aplicativo, sem chaves nem documentos (para mandar ao suporte). */
  diagnostico: () => chamar<{ texto: string }>("diagnostico", {}, 10_000),
  /** Propostas de todas as empresas coletadas para a Análise de empresas (ainda não enviadas à plataforma). */
  propostasColetadas: () => chamar<{ propostas: (Record<string, unknown> & { id: string })[]; restantes: number }>("propostasColetadas", {}, 8_000),
  propostasEnviadas: (chaves: string[]) => chamar<{ ok: boolean }>("propostasEnviadas", { chaves }, 8_000),
  /** Classificação do item (melhor lance de cada participante), lida na hora. */
  classificacao: (compra: string, item: number) => chamar<{ posicoes: { valor: number; nosso: boolean }[]; em: number }>("classificacao", { compra, item }, 60_000),
  /** Participações lidas pelo aplicativo (aba Acompanhamento). compra: ler essa já; atualizar: ler tudo já. */
  acompanhamento: (compra = "", atualizar = false, desde = 0, mais = false, ate = 0) => chamar<PainelAcompanhamento>("acompanhamento", { compra, atualizar, desde, mais, ate }, 8_000),
  /** Consulta ou ação do fornecedor no Compras.gov.br (só endereços de uma lista fechada no aplicativo). */
  fornecedor: (pedido: PedidoFornecedor, tempoMs = 130_000) => chamar<RespostaFornecedor>("fornecedor", { pedido }, tempoMs),
  /** Mensagem ao pregoeiro (só vai quando o pregoeiro abriu a conversa para você). */
  mensagem: (compra: string, item: number, texto: string) => chamar<{ ok: boolean }>("mensagem", { compra, item, texto }, 20_000),
  /** Lista de compras em disputa do fornecedor (a página oficial carrega e o aplicativo lê). */
  compras: (atualizar: boolean) => chamar<{ compras: unknown; capturadaEm: number | null }>("compras", { atualizar }, 150_000),
  itens: (compra: string) => chamar<unknown>("itens", { compra }, 15_000),
  lance: (compra: string, item: number, valor: number, fase: string) => chamar<RespostaLance>("lance", { compra, item, valor, fase }, 15_000),
};

export interface MedidaLeitura {
  teste: string;
  tamanho?: number;
  status: number;
  ms: number;
  veio: number;
  total: number;
  paginas: number;
  kb: number;
  aceitou: boolean;
  erro?: string;
}

export interface ResultadoTesteLeitura {
  medidas: MedidaLeitura[];
  total: number;
  usar: number;
  antes: { pedidos: number; ms: number };
  depois: { pedidos: number; ms: number };
  diagnostico: string;
}

/** Teste do robô (página Disputas): velocidade de cada parte do caminho do lance, erros e sugestões. */
export interface ItemTesteRobo {
  grupo: string;
  nome: string;
  estado: "ok" | "atencao" | "erro" | "info";
  valor: string;
  dica?: string;
}
export interface ResultadoTesteRobo {
  itens: ItemTesteRobo[];
  resumo: string;
  texto: string;
}

/** Relatório salvo no fim de cada disputa (resultado, resumo e linha do tempo completa do item). */
export interface RelatorioDisputa {
  nome: string;
  em: number;
  titulo: string;
  resultado: string;
}
