import { ErroCompras } from "../../robo/ErroCompras";
import { BellRing, ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Download, Eye, Mail, FileUp, FolderOpen, Gavel, Loader2, MessageSquare, Paperclip, RefreshCw, Send, Trash2 } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  definirCodigoSolicitada,
  idEmpresa,
  type AnexoCompras,
  cnpjFormatadoAcomp,
  type CompraAcomp,
  dataDe,
  type FaseRecursal,
  type ItemAcomp,
  lerAnexos,
  lerFaseRecursal,
  lerItemComPropostas,
  lerMensagem,
  lerProposta,
  type MensagemAcomp,
  type PropostaEmpresa,
  propostasDoItem,
  propostasBrutasDoItem,
  calcularChance,
  ROTULO_CHANCE,
} from "../../../shared/acompanhamento";
import { api, mensagemDeErro } from "../../api";
import { nomeParaCompras } from "../../documentos/zip";
import { licitacaoDaCompra } from "./sugestoesQuadro";
import { avisar, Modal } from "../../components/Ui";
import { EsqueletoCartoes, EsqueletoLinhas } from "../../components/Esqueleto";
import { type Conteudo, montarConteudo, Visor } from "../../components/PreviaArquivo";
import { formatarMoeda } from "../../formato";
import { type PedidoFornecedor, ponte } from "../../robo/ponte";

// "Ver item" do Compras.gov.br dentro da plataforma, no mesmo desenho da tela oficial:
// Minha proposta (classificação, declarações, UF, chat, proposta, anexos, diligências, recursos e lances) e
// Todas as propostas (empresas em ordem; a seta abre o chat, a proposta, os anexos e as diligências de cada uma).
// Quem consulta é o aplicativo, com a sua sessão do gov.br; as ações só vão depois de você confirmar.

const FE = "/comprasnet-fase-externa";

export const COR_CHANCE: Record<string, string> = { ganhou: "verde", alta: "verde", media: "amarelo", baixa: "vermelho", fora: "cinza", aguardando: "azul", encerrado: "cinza" };

export async function pedir(p: PedidoFornecedor) {
  const r = await ponte.fornecedor(p);
  if (r.status >= 400 || r.status === 0) {
    const m = (r.mensagem ?? "").trim();
    const erro = new Error(m && m !== "[]" && m !== "{}" ? m : `O Compras.gov.br respondeu ${r.status || "sem dados"}.`) as Error & { status?: number };
    erro.status = r.status;
    throw erro;
  }
  return r;
}

/** Tela do fornecedor e, se ela não existir para esta compra, a tela pública com a mesma informação. */
async function consultar(caminhoV: string, opcoes: { captcha?: boolean; query?: string } = {}) {
  const { captcha = true, query = "" } = opcoes;
  try {
    return (await pedir({ caminho: `${FE}${caminhoV}`, captcha, query })).dados;
  } catch (e) {
    const st = (e as { status?: number }).status;
    if (st !== 403 && st !== 404 && !/40[34]|não encontr|not found|no static resource/i.test(mensagemDeErro(e))) throw e;
    return (await pedir({ caminho: `${FE}/public${caminhoV}`, captcha: true, query })).dados;
  }
}

function salvarArquivo(r: { base64?: string; nome?: string; tipo?: string }, nomePadrao: string) {
  if (!r.base64) throw new Error("O Compras.gov.br não devolveu o arquivo.");
  const bin = Uint8Array.from(atob(r.base64), (c) => c.charCodeAt(0));
  const url = URL.createObjectURL(new Blob([bin], { type: r.tipo || "application/octet-stream" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = r.nome && r.nome !== "arquivo" ? r.nome : nomePadrao;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

async function lerArquivo(f: File) {
  if (f.size > 30 * 1024 * 1024) throw new Error(`"${f.name}" passa de 30 MB: o Compras.gov.br aceita arquivos de até 30 MB.`);
  const buf = new Uint8Array(await f.arrayBuffer());
  let s = "";
  for (let i = 0; i < buf.length; i += 32768) s += String.fromCharCode(...buf.subarray(i, i + 32768));
  // O seletor de arquivos do Compras.gov.br recusa nomes com acentos e caracteres especiais: vai com o nome limpo.
  return { nome: nomeParaCompras(f.name), tipo: f.type || "application/octet-stream", base64: btoa(s) };
}

const dataHora = (s: string) => {
  const t = dataDe(s);
  return t ? new Date(t).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "";
};
const hora = (s: string) => {
  const t = dataDe(s);
  return t ? new Date(t).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" }) : "";
};
const moeda4 = (v: number | null) => (v == null ? "—" : v.toLocaleString("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2, maximumFractionDigits: 4 }));

// Respostas já lidas nesta sessão: abrir e fechar um item (ou trocar de aba) mostra na hora o que já veio,
// e relê por trás se tiver mais de 1 minuto.
const memoria = new Map<string, { em: number; dados: unknown; pedido?: Promise<unknown> }>();
const VALIDADE = 60_000;

/** Lê (ou reaproveita) uma consulta ao Compras.gov.br; pedidos iguais ao mesmo tempo viram um só. */
export function lerComMemoria<T>(chave: string, carregar: () => Promise<T>, forcar = false): Promise<T> {
  const m = memoria.get(chave);
  if (m?.pedido) return m.pedido as Promise<T>;
  if (!forcar && m && Date.now() - m.em < VALIDADE) return Promise.resolve(m.dados as T);
  const pedido = carregar().then(
    (dados) => {
      memoria.set(chave, { em: Date.now(), dados });
      return dados;
    },
    (e) => {
      if (m && m.em > 0) memoria.set(chave, { em: m.em, dados: m.dados });
      else memoria.delete(chave);
      throw e;
    },
  );
  memoria.set(chave, { em: m?.em ?? 0, dados: m?.dados, pedido });
  return pedido;
}

export function jaLido<T>(chave: string): T | null {
  const m = memoria.get(chave);
  return m && m.em > 0 ? (m.dados as T) : null;
}

/** Carrega quando a parte aparece, com "tentar de novo"; mostra na hora o que já foi lido. */
function useCarga<T>(ativo: boolean, carregar: () => Promise<T>, chave: string) {
  const [estado, setEstado] = useState<{ carregando: boolean; erro: string; dados: T | null }>(() => ({ carregando: false, erro: "", dados: jaLido<T>(chave) }));
  const [vez, setVez] = useState(0);
  const ref = useRef(carregar);
  ref.current = carregar;
  useEffect(() => {
    if (!ativo) return;
    let vivo = true;
    const antes = jaLido<T>(chave);
    setEstado({ carregando: antes == null, erro: "", dados: antes });
    lerComMemoria(chave, () => ref.current(), vez > 0)
      .then((dados) => vivo && setEstado({ carregando: false, erro: "", dados }))
      .catch((e) => vivo && setEstado((x) => ({ ...x, carregando: false, erro: mensagemDeErro(e) })));
    return () => {
      vivo = false;
    };
  }, [ativo, vez, chave]);
  return { ...estado, recarregar: useCallback(() => setVez((v) => v + 1), []) };
}

function Estado({ carregando, erro, recarregar, children, forma = "linhas" }: { carregando: boolean; erro: string; recarregar: () => void; children: ReactNode; forma?: "linhas" | "cartoes" }) {
  if (carregando)
    return forma === "cartoes" ? (
      <EsqueletoCartoes quantos={3} comAvatar={false} rotulo="Consultando o Compras.gov.br" />
    ) : (
      <EsqueletoLinhas linhas={4} rotulo="Consultando o Compras.gov.br" />
    );
  if (erro)
    return (
      <ErroCompras erro={erro} aoTentar={recarregar} />
    );
  return <>{children}</>;
}

/** Bloco que abre e fecha, como "Chat", "Proposta", "Anexos" e "Diligências" da tela oficial. */
function Secao({ titulo, aberta: inicial = false, extra, children }: { titulo: string; aberta?: boolean; extra?: ReactNode; children: (aberta: boolean) => ReactNode }) {
  const [aberta, setAberta] = useState(inicial);
  return (
    <section className={`secao-compras ${aberta ? "aberta" : ""}`}>
      <button className="titulo-secao-compras" onClick={() => setAberta((v) => !v)} aria-expanded={aberta}>
        <ChevronDown size={16} /> {titulo} {extra}
      </button>
      {aberta && <div className="corpo-secao-compras">{children(aberta)}</div>}
    </section>
  );
}

let codigoSolicitadaLido: Promise<boolean> | null = null;
/** Lê na tabela oficial (/v1/enums) o código de "SOLICITADA" — é ele que diz se o pregoeiro pediu anexos, negociação... */
export function lerCodigoSolicitada(): Promise<boolean> {
  codigoSolicitadaLido ??= pedir({ caminho: `${FE}/v1/enums` })
    .then((r) => {
      const lista = Array.isArray(r.dados) ? (r.dados as Record<string, unknown>[]) : [];
      const e = lista.find((x) => x.name === "SituacaoSolicitacaoAoParticipanteEnum");
      const v = (Array.isArray(e?.values) ? (e.values as Record<string, unknown>[]) : []).find((x) => x.enumName === "SOLICITADA");
      if (v?.value == null) return false;
      definirCodigoSolicitada(String(v.value));
      return true;
    })
    .catch(() => {
      codigoSolicitadaLido = null;
      return false;
    });
  return codigoSolicitadaLido;
}

/** Qual endereço das propostas funcionou em cada compra (a etapa vale para todos os itens dela): os outros itens vão
 *  direto nele, em vez de tentar até 4 endereços em cada item (eram ~10 pedidos em meio segundo e o Compras.gov.br
 *  respondia "429 – pedidos demais"). */
const rotaPropostas = new Map<string, "selecao" | "propostas" | "iniciais">();

/** Erro de "pedidos demais" do Compras.gov.br. */
export const pedidosDemais = (e: unknown) => (e as { status?: number }).status === 429 || /429|too many requests|pedidos demais/i.test(mensagemDeErro(e));

/** Propostas do item (a sua e as de todas as empresas), como a tela do item no Compras.gov.br. */
export async function carregarPropostas(compra: CompraAcomp, numeroItem: number, cnpj: string) {
  const base = `/v1/compras/${compra.chave}/itens/${numeroItem}`;
  // 1) tela da fase de seleção ("Todas as propostas" oficial); 2) item com as propostas; 3) propostas iniciais.
  // "Não existe ainda" inclui as recusas por etapa: com a disputa encerrada e o julgamento ainda não iniciado, o
  // Compras.gov.br recusa a tela da seleção ("A etapa de julgamento de propostas ainda não foi iniciada").
  const naoExiste = (e: unknown) => !pedidosDemais(e) && ([400, 403, 404, 409, 422].includes((e as { status?: number }).status ?? 0) || /40[0349]|422|não encontr|not found|sem dados|não permite|nao permite|não foi iniciad|ainda não/i.test(mensagemDeErro(e)));
  let aviso = "";
  const rotas = {
    selecao: async () => lerItemComPropostas(await consultar(`/v1/compras/${compra.chave}/em-selecao-fornecedores/itens/${numeroItem}/propostas`, { query: "ordenacao-propostas=P", captcha: false }), cnpj),
    propostas: async () => lerItemComPropostas(await consultar(`${base}/propostas`), cnpj),
    iniciais: async () => lerItemComPropostas({ propostasItem: propostasBrutasDoItem(await consultar(`${base}/propostas-iniciais`, { captcha: false }), numeroItem) }, cnpj),
  };
  // Com a rota já descoberta nesta compra, começa por ela (as anteriores já falharam aqui pela etapa da compra).
  const todas = ["selecao", "propostas", "iniciais"] as const;
  const ordem = todas.slice(Math.max(0, todas.indexOf(rotaPropostas.get(compra.chave) ?? "selecao")));
  for (const rota of ordem) {
    try {
      const lido = await rotas[rota]();
      if (lido.todas.length || rota === "iniciais") {
        rotaPropostas.set(compra.chave, rota);
        return { ...lido, iniciais: rota === "iniciais", aviso };
      }
    } catch (e) {
      if (!naoExiste(e)) throw e;
      aviso ||= mensagemDeErro(e);
    }
  }
  // Antes do julgamento e sem propostas iniciais: mostra sem erro, com o motivo.
  return { ...lerItemComPropostas({ propostasItem: [] }, cnpj), iniciais: true, aviso };
}
export type PropostasDoItem = Awaited<ReturnType<typeof carregarPropostas>>;

/** Propostas iniciais do item (antes da disputa): é onde aparecem as desclassificadas na análise das propostas. */
async function carregarIniciais(compra: CompraAcomp, numeroItem: number): Promise<PropostaEmpresa[]> {
  const todas: PropostaEmpresa[] = [];
  for (let pagina = 0; pagina < 5; pagina++) {
    let d: unknown;
    try {
      d = await consultar(`/v1/compras/${compra.chave}/itens/${numeroItem}/propostas-iniciais`, { captcha: false, query: `pagina=${pagina}&tamanhoPagina=100` });
    } catch {
      break; // sem propostas iniciais para mostrar: fica só a lista da seleção
    }
    const lidas = propostasDoItem(d, numeroItem);
    todas.push(...lidas);
    if (lidas.length < 100) break;
  }
  return todas;
}
export const chavePropostas = (compra: CompraAcomp, numeroItem: number) => `propostas:${compra.chave}:${numeroItem}`;

/** Lê as propostas de vários itens por trás, um de cada vez e com uma pausa entre eles, para os cartões já
 *  mostrarem a análise. Se o Compras.gov.br responder "pedidos demais" (429), para — o item mostra quando aberto. */
export async function preCarregarPropostas(compra: CompraAcomp, itens: number[], cnpj: string, aoLer: () => void, parar: () => boolean) {
  const fila = itens.filter((n) => !jaLido(chavePropostas(compra, n)));
  for (let i = 0; i < fila.length && !parar(); i++) {
    if (i > 0) await new Promise((r) => setTimeout(r, 400));
    try {
      await lerComMemoria(chavePropostas(compra, fila[i]), () => carregarPropostas(compra, fila[i], cnpj));
      aoLer();
    } catch (e) {
      if (pedidosDemais(e)) return; // o Compras pediu para ir mais devagar: não insiste
      /* o item mostra o erro quando for aberto */
    }
  }
}

/** Análise rápida do item a partir das propostas: quem está à frente, desclassificadas e a distância para a 1ª válida. */
export function analisarPropostas(dados: PropostasDoItem | null, cnpj: string) {
  if (!dados?.todas.length) return null;
  const todas = dados.todas;
  const minhaPos = todas.findIndex((p) => p.cnpj === cnpj);
  const aFrente = minhaPos > 0 ? todas.slice(0, minhaPos) : [];
  const validas = todas.filter((p) => !p.desclassificada);
  const primeiraValida = validas[0] ?? null;
  const minha = minhaPos >= 0 ? todas[minhaPos] : null;
  const meu = minha ? (minha.valorNegociado ?? minha.valorOfertado ?? minha.valor) : null;
  const dela = primeiraValida ? (primeiraValida.valorNegociado ?? primeiraValida.valorOfertado ?? primeiraValida.valor) : null;
  const posicaoValida = minha && !minha.desclassificada ? validas.findIndex((p) => p.cnpj === cnpj) + 1 : null;
  return {
    minhaColocacao: minha ? (minha.colocacao ?? minhaPos + 1) : null,
    total: todas.length,
    desclassificadas: todas.filter((p) => p.desclassificada).length,
    aFrente: aFrente.length,
    aFrenteValidas: aFrente.filter((p) => !p.desclassificada).length,
    aFrenteSemAnexos: aFrente.filter((p) => !p.desclassificada && p.quantidadeAnexos === 0).length,
    posicaoValida,
    souPrimeira: !!minha && primeiraValida?.cnpj === cnpj,
    diferenca: meu != null && dela != null && primeiraValida?.cnpj !== cnpj ? meu - dela : null,
    diferencaPct: meu != null && dela ? ((meu - dela) / dela) * 100 : null,
    primeiraValida,
  };
}

/**
 * Situação do item para você, pela sua proposta (quando as propostas já foram lidas) ou pela lista de itens:
 * chance, explicação e um texto curto do momento (adjudicada, aguardando o pregoeiro...).
 */
export function estadoDoItem(item: ItemAcomp, dados: PropostasDoItem | null, cnpj: string) {
  const analise = analisarPropostas(dados, cnpj);
  const minha = dados?.minha ?? null;
  const situacaoItem = dados?.situacaoItem ?? "";
  const aguardandoJulgamento = !!dados?.aviso && /julgamento/i.test(dados.aviso);
  if (!minha) {
    return {
      chance: item.chance,
      explicacao: aguardandoJulgamento ? "A disputa acabou; a classificação final sai quando o pregoeiro iniciar o julgamento." : item.explicacao,
      momento: aguardandoJulgamento ? "Disputa encerrada — aguardando o pregoeiro iniciar o julgamento" : item.situacao || item.etapa || "",
      colocacao: item.colocacao,
      total: item.participantes,
      analise,
    };
  }
  const pendencias = minha.pendencias.length ? minha.pendencias : item.pendencias;
  const { chance, explicacao } = calcularChance(
    { colocacao: analise?.posicaoValida ?? minha.colocacao, codigoSituacao: minha.codigo, pendencias, chatAberto: minha.chatAberto || item.chatAberto, participantes: analise?.total ?? null },
    "",
    minha.desclassificada,
  );
  const homologado = /homolog/i.test(situacaoItem) || /homolog/i.test(item.etapa);
  let momento = "";
  if (minha.codigo === "6") momento = homologado ? "Adjudicada e homologada para você" : "Adjudicada para você — aguardando homologação";
  else if (minha.desclassificada) momento = minha.situacao || "Proposta desclassificada";
  else if (minha.codigo === "5") momento = "Inabilitada";
  else if (pendencias.length) momento = `Convocada: ${pendencias.map((p) => p.rotulo.toLowerCase()).join(", ")}`;
  else if (minha.codigo === "4") momento = "Habilitada — aguardando adjudicação";
  else if (minha.codigo === "3") momento = "Proposta aceita — aguardando habilitação";
  else if (analise?.souPrimeira) momento = "1ª colocada — aguardando o pregoeiro analisar a sua proposta";
  else if (analise?.posicaoValida) momento = `Na fila: ${analise.posicaoValida}ª entre as propostas válidas`;
  else momento = minha.situacao || situacaoItem || item.etapa || "";
  if (aguardandoJulgamento && !minha.desclassificada && !pendencias.length && !["3", "4", "6"].includes(minha.codigo)) momento = "Disputa encerrada — aguardando o pregoeiro iniciar o julgamento";
  return { chance, explicacao, momento, colocacao: analise?.minhaColocacao ?? minha.colocacao, total: analise?.total ?? item.participantes, analise };
}

/** Mensagens da compra sobre este item: se o pregoeiro falou com você e qual foi a última. */
export function conversaDoItem(mensagens: MensagemAcomp[], numeroItem: number, cnpj: string) {
  // Grupo: o Compras.gov.br às vezes guarda as mensagens com o número do grupo sem o sinal (-1 → 1).
  const doItem = mensagens.filter((m) => m.item === numeroItem || (numeroItem < 0 && m.item === -numeroItem));
  const paraVoce = doItem.filter((m) => m.quem === "pregoeiro" && !!cnpj && (m.destinatario === cnpj || m.texto.replace(/\D/g, "").includes(cnpj)));
  const ultima = [...paraVoce].sort((a, b) => dataDe(b.dataHora) - dataDe(a.dataHora))[0] ?? null;
  return { total: doItem.length, paraVoce: paraVoce.length, ultima };
}

type Aba = "minha" | "todos" | "lances";

export function ItemCompras({
  compra,
  item,
  cnpj,
  abaInicial = "minha",
  participa = true,
  anterior,
  proximo,
  aoVoltar,
}: {
  compra: CompraAcomp;
  item: ItemAcomp;
  cnpj: string;
  abaInicial?: Aba;
  /** Item sem proposta sua: mostra só as propostas de todos e os lances. */
  participa?: boolean;
  anterior?: () => void;
  proximo?: () => void;
  aoVoltar?: () => void;
}) {
  const [aba, setAba] = useState<Aba>(participa ? abaInicial : "todos");
  const dados = useCarga(true, () => carregarPropostas(compra, item.numero, cnpj), chavePropostas(compra, item.numero));
  const nomes = useMemo(() => new Map((dados.dados?.todas ?? []).map((p) => [p.cnpj, p.empresa])), [dados.dados]);
  // Reserva: a sua proposta como veio na lista de itens (aparece na hora, antes da tela do item responder).
  const minha = dados.dados?.minha ?? (item.propostaBruta ? lerProposta(item.propostaBruta) : null);
  const participantes = dados.dados?.participantes ?? item.participantes;
  const estado = estadoDoItem(item, dados.dados, cnpj);
  const colocacao = estado.colocacao ?? minha?.colocacao ?? item.colocacao;
  const analise = estado.analise;
  const conversa = conversaDoItem(compra.mensagens, item.numero, cnpj);
  const iniciaisCarga = useCarga(aba === "todos" && !!dados.dados && !dados.dados.iniciais, () => carregarIniciais(compra, item.numero), `iniciais:${compra.chave}:${item.numero}`);
  const extras = useMemo(() => {
    const presentes = new Set((dados.dados?.todas ?? []).map((p) => p.cnpj));
    return (iniciaisCarga.dados ?? [])
      .filter((p) => p.cnpj && !presentes.has(p.cnpj))
      .map((p) => ({ ...p, desclassificada: true, colocacao: null, situacao: p.situacao || "Desclassificada na análise das propostas" }));
  }, [iniciaisCarga.dados, dados.dados]);
  // Convocações abertas: as da lista de itens e as da sua proposta (sem repetir).
  const pendencias = [...item.pendencias, ...(minha?.pendencias ?? [])].filter((p, i, l) => l.findIndex((x) => x.tipo === p.tipo) === i);
  const convocadoAnexos = pendencias.some((p) => p.tipo === "anexos");
  const emDiligencia = pendencias.some((p) => p.tipo === "diligencia");
  const chat = useRef<HTMLDivElement>(null);

  return (
    <div className="item-compras cn-item-pagina">
      <div className="cn-item-cabeca">
        <div className="cn-item-desc">
          <strong>
            {item.numero} &nbsp;{item.descricao.toUpperCase()}
          </strong>
          <span className="cn-status">{estado.momento || item.etapa || item.situacao || "—"}</span>
        </div>
        {item.numero < 0 ? (
          <dl className="cn-item-qtd">
            <dt>Grupo</dt>
            <dd>os itens e os valores ficam em Proposta</dd>
          </dl>
        ) : (
          <dl className="cn-item-qtd">
            <dt>Qtde solicitada</dt>
            <dd>{item.quantidade ?? "—"}</dd>
            <dt>Valor estimado (unitário)</dt>
            <dd>{item.valorEstimado != null ? moeda4(item.valorEstimado) : "Não informado"}</dd>
          </dl>
        )}
        <div className="cn-item-acoes">
          {participa && (
            <button
              className="cn-icone"
              title="Ir para o chat"
              aria-label="Ir para o chat"
              onClick={() => {
                setAba("minha");
                setTimeout(() => chat.current?.scrollIntoView({ behavior: "smooth", block: "start" }), 50);
              }}
            >
              <Mail size={15} />
            </button>
          )}
          <button className="cn-icone" onClick={anterior} disabled={!anterior} aria-label="Item anterior" title="Item anterior">
            <ChevronLeft size={16} />
          </button>
          <button className="cn-icone" onClick={proximo} disabled={!proximo} aria-label="Próximo item" title="Próximo item">
            <ChevronRight size={16} />
          </button>
          {aoVoltar && (
            <button className="cn-icone" onClick={aoVoltar} aria-label="Voltar para os itens" title="Voltar para os itens">
              <ChevronUp size={16} />
            </button>
          )}
        </div>
      </div>

      <div className="abas-compras cn-abas" role="tablist">
        {participa && (
          <button role="tab" aria-selected={aba === "minha"} className={aba === "minha" ? "ativo" : ""} onClick={() => setAba("minha")}>
            Minha proposta
          </button>
        )}
        <button role="tab" aria-selected={aba === "todos"} className={aba === "todos" ? "ativo" : ""} onClick={() => setAba("todos")}>
          Todas as propostas
        </button>
        <button role="tab" aria-selected={aba === "lances"} className={aba === "lances" ? "ativo" : ""} onClick={() => setAba("lances")}>
          Lances
        </button>
      </div>

      {aba === "minha" && (
        <div className="cn-painel">
          <div className="cn-resumo resumo-minha-proposta">
            <div>
              <span>Classificação</span>
              <strong>{colocacao != null ? `${colocacao}º${participantes ? ` de ${participantes} propostas` : ""}` : "—"}</strong>
            </div>
            <div>
              <span>Declarações</span>
              <strong>ME/EPP: {minha?.meEpp || compra.meEpp ? "Sim" : compra.meEpp === false || minha ? "Não" : "—"}</strong>
            </div>
            <div>
              <span>UF do fornecedor</span>
              <strong>{minha?.uf || compra.uf || "—"}</strong>
            </div>
            <div>
              <span>Chance</span>
              <span className={`chip ${COR_CHANCE[estado.chance]}`} title={estado.explicacao}>
                {ROTULO_CHANCE[estado.chance]}
              </span>
            </div>
          </div>
          {pendencias.length > 0 && (
            <div className="faixa-pendencias">
              <BellRing size={16} />
              <span>
                <strong>Convocação aberta:</strong> {pendencias.map((p) => p.rotulo).join(" · ")}
                {minha?.dataLimite && <> — prazo {dataHora(minha.dataLimite)}</>}
              </span>
            </div>
          )}
          <ul className="analise-item cn-analise">
            {analise?.souPrimeira && <li className="bom">Você é a 1ª proposta válida: é a próxima (ou a atual) a ser analisada pelo pregoeiro.</li>}
            {analise && !analise.souPrimeira && analise.aFrenteValidas > 0 && (
              <li>
                {analise.aFrenteValidas === 1 ? "1 empresa válida à sua frente" : `${analise.aFrenteValidas} empresas válidas à sua frente`}
                {analise.aFrente > analise.aFrenteValidas ? ` (e ${analise.aFrente - analise.aFrenteValidas} já desclassificada${analise.aFrente - analise.aFrenteValidas > 1 ? "s" : ""})` : ""}.
                {analise.aFrenteSemAnexos > 0 && <strong> {analise.aFrenteSemAnexos} sem anexos — se o edital exige, tende a ser recusada.</strong>}
              </li>
            )}
            {analise?.diferenca != null && analise.diferenca > 0 && (
              <li>
                Seu valor está {formatarMoeda(analise.diferenca)} acima da 1ª válida{analise.diferencaPct != null ? ` (${analise.diferencaPct.toFixed(1).replace(".", ",")}%)` : ""}.
              </li>
            )}
            {conversa.paraVoce > 0 && (
              <li className="atencao">
                O pregoeiro falou com você neste item{conversa.paraVoce > 1 ? ` (${conversa.paraVoce} mensagens)` : ""}
                {conversa.ultima ? `: “${resumir(conversa.ultima.texto, 110)}”` : "."}
              </li>
            )}
          </ul>

          <div ref={chat} className="cn-secoes">
            <Secao titulo="Chat" aberta>
              {() => <Chat compra={compra} item={item} cnpj={cnpj} nomes={nomes} participante={cnpj} podeEscrever comTodas />}
            </Secao>
            <Secao titulo="Proposta" aberta={!!minha?.desclassificada}>
              {() => (
                <Estado carregando={dados.carregando && !minha} erro={minha ? "" : dados.erro} recarregar={dados.recarregar}>
                  {minha ? (
                    <DadosProposta p={minha} quantidadeItem={item.quantidade} grupo={{ compra, numero: item.numero }} />
                  ) : (
                    <p className="texto-fraco">O Compras.gov.br ainda não mostra a sua proposta deste item{dados.dados?.aviso ? `: ${dados.dados.aviso}` : "."}</p>
                  )}
                </Estado>
              )}
            </Secao>
            <Secao titulo="Anexos" aberta={convocadoAnexos}>
              {() => <MeusAnexos compra={compra} item={item} cnpj={cnpj} convocado={convocadoAnexos} />}
            </Secao>
            <Secao titulo="Diligências" aberta={emDiligencia}>
              {() => <Diligencias compra={compra} item={item} cnpj={cnpj} podeEnviar={emDiligencia} />}
            </Secao>
            <Secao titulo="Recursos">{() => <Recursos compra={compra} item={item} cnpj={cnpj} nomes={nomes} />}</Secao>
          </div>
        </div>
      )}

      {aba === "todos" && (
        <Estado carregando={dados.carregando} erro={dados.erro} recarregar={dados.recarregar} forma="cartoes">
          <TodasPropostas
            compra={compra}
            item={item}
            cnpj={cnpj}
            lista={dados.dados?.todas ?? []}
            iniciais={!!dados.dados?.iniciais}
            nomes={nomes}
            analise={analise}
            extras={extras}
            carregandoExtras={iniciaisCarga.carregando}
          />
        </Estado>
      )}

      {aba === "lances" && <Lances compra={compra} item={item} cnpj={cnpj} nomes={nomes} />}

      {aoVoltar && (
        <div className="cn-rodape-item">
          <button className="botao secundario" onClick={aoVoltar}>
            Voltar
          </button>
        </div>
      )}
    </div>
  );
}

const resumir = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

function DadosProposta({ p, quantidadeItem, grupo }: { p: PropostaEmpresa; quantidadeItem?: number | null; grupo?: { compra: CompraAcomp; numero: number } }) {
  if (grupo && grupo.numero < 0) return <PropostaDoGrupo p={p} compra={grupo.compra} grupo={grupo.numero} />;
  const q = p.quantidade ?? quantidadeItem ?? null;
  const total = (unit: number | null, informado: number | null) => (informado != null ? informado : unit != null && q != null ? unit * q : null);
  const linha = (rotulo: string, unit: number | null, informado: number | null, destaque = false) => (
    <div className={destaque ? "destaque" : ""}>
      <span>{rotulo}</span>
      <strong>{unit != null ? moeda4(unit) : "—"}</strong>
      <small>{total(unit, informado) != null ? `Total ${moeda4(total(unit, informado))}` : ""}</small>
    </div>
  );
  const atual = p.valorNegociado != null ? "negociado" : "ofertado";
  return (
    <div className="dados-proposta-compras">
      {linha("Valor inicial (proposta)", p.valorProposta, p.totalProposta)}
      {linha("Valor ofertado (após lances)", p.valorOfertado, p.totalOfertado, atual === "ofertado")}
      {linha("Valor negociado", p.valorNegociado, p.totalNegociado, atual === "negociado")}
      {p.valorSugerido != null && linha("Sugerido pelo pregoeiro", p.valorSugerido, null)}
      <div>
        <span>Quantidade ofertada</span>
        <strong>{q ?? "—"}</strong>
      </div>
      <div>
        <span>Marca / fabricante</span>
        <strong>{p.marca || "—"}</strong>
      </div>
      <div>
        <span>Modelo / versão</span>
        <strong>{p.modelo || "—"}</strong>
      </div>
      {(p.situacao || p.motivo) && (
        <div className="largura-toda">
          <span>Situação</span>
          <strong className={p.desclassificada ? "texto-vermelho" : ""}>{p.situacao || "—"}</strong>
          {p.motivo && <span className="motivo-acomp">Motivo: {p.motivo}</span>}
        </div>
      )}
    </div>
  );
}

// ---------- Proposta de um grupo: os totais e os itens de dentro dele (como a tela do Compras.gov.br) ----------

interface SubitemAcomp {
  numero: number;
  descricao: string;
  quantidade: number | null;
  estimado: number | null;
  ofertado: number | null;
  negociado: number | null;
}

const numeroOuNulo = (v: unknown): number | null => (typeof v === "number" && Number.isFinite(v) ? v : typeof v === "string" && v.trim() !== "" && Number.isFinite(Number(v)) ? Number(v) : null);

/** Valor unitário de um campo de valor do Compras.gov.br ({valorCalculado: {valorUnitario}}, {valorInformado} ou número). */
function unitarioCompras(v: unknown): number | null {
  if (v && typeof v === "object") {
    const o = v as Record<string, unknown>;
    const calc = o.valorCalculado;
    if (calc && typeof calc === "object") return numeroOuNulo((calc as Record<string, unknown>).valorUnitario);
    return numeroOuNulo(o.valorInformado) ?? numeroOuNulo(o.valorUnitario) ?? numeroOuNulo(calc);
  }
  return numeroOuNulo(v);
}

function listaDaResposta(d: unknown): Record<string, unknown>[] {
  if (Array.isArray(d)) return d as Record<string, unknown>[];
  if (d && typeof d === "object") {
    for (const k of ["itens", "resultado", "content", "subItens", "lista"]) {
      const v = (d as Record<string, unknown>)[k];
      if (Array.isArray(v)) return v as Record<string, unknown>[];
    }
  }
  return [];
}

export function lerSubitemAcomp(x: Record<string, unknown>): SubitemAcomp {
  const proposta = (x.propostaItem ?? x.proposta ?? {}) as Record<string, unknown>;
  const valores = (proposta.valores ?? x.valores ?? {}) as Record<string, unknown>;
  const detalhe = (x.detalhamento ?? {}) as Record<string, unknown>;
  return {
    numero: numeroOuNulo(x.numero) ?? 0,
    descricao: String(x.descricao ?? x.descricaoDetalhada ?? detalhe.descricao ?? x.nome ?? ""),
    quantidade: numeroOuNulo(x.quantidadeSolicitada ?? x.quantidade),
    estimado: numeroOuNulo(x.valorEstimadoUnitario ?? x.valorEstimado),
    ofertado: unitarioCompras(valores.valorPropostaInicialOuLances) ?? unitarioCompras(proposta.valorOfertado) ?? unitarioCompras(x.melhorValorFornecedor),
    negociado: unitarioCompras(valores.valorNegociado) ?? unitarioCompras(proposta.valorNegociado),
  };
}

/** Itens de dentro do grupo, com a proposta da empresa em cada um (e, se a tela da seleção ainda não existir, ao
 *  menos a quantidade e o valor estimado de cada item). */
async function carregarItensDoGrupo(compra: CompraAcomp, grupo: number, cnpj: string): Promise<SubitemAcomp[]> {
  let lista: Record<string, unknown>[] = [];
  if (cnpj) {
    try {
      lista = listaDaResposta(
        await consultar(`/v1/compras/${compra.chave}/em-selecao-fornecedores/participacoes/${cnpj}/itens/${grupo}/itens-grupo/propostas`, { captcha: false, query: "pagina=0&tamanhoPagina=100" }),
      );
    } catch (e) {
      if (pedidosDemais(e)) throw e;
    }
  }
  if (!lista.length) {
    lista = listaDaResposta(await consultar(`/v1/compras/${compra.chave}/itens/${grupo}/itens-grupo`, { query: "situacoes=1,2,3,4,5,6,7,8,9,13,14&pagina=0&tamanhoPagina=100" }));
  }
  return lista.map(lerSubitemAcomp).filter((s) => s.numero > 0).sort((a, b) => a.numero - b.numero);
}

function PropostaDoGrupo({ p, compra, grupo }: { p: PropostaEmpresa; compra: CompraAcomp; grupo: number }) {
  const itens = useCarga(true, () => carregarItensDoGrupo(compra, grupo, p.cnpj), `itens-grupo:${compra.chave}:${grupo}:${p.cnpj}`);
  const total = (rotulo: string, v: number | null, destaque = false) => (
    <div className={destaque ? "destaque" : ""}>
      <span>{rotulo}</span>
      <strong>{v != null ? moeda4(v) : "—"}</strong>
    </div>
  );
  return (
    <div className="proposta-grupo-compras">
      <div className="dados-proposta-compras">
        {total("Valor proposta (total)", p.totalProposta ?? p.valorProposta)}
        {total("Valor ofertado (total)", p.totalOfertado ?? p.valorOfertado, p.totalNegociado == null)}
        {total("Valor negociado (total)", p.totalNegociado ?? p.valorNegociado, p.totalNegociado != null)}
        {(p.situacao || p.motivo) && (
          <div className="largura-toda">
            <span>Situação</span>
            <strong className={p.desclassificada ? "texto-vermelho" : ""}>{p.situacao || "—"}</strong>
            {p.motivo && <span className="motivo-acomp">Motivo: {p.motivo}</span>}
          </div>
        )}
      </div>
      <Estado carregando={itens.carregando} erro={itens.erro} recarregar={itens.recarregar}>
        {itens.dados && itens.dados.length > 0 ? (
          <ul className="itens-grupo-compras">
            {itens.dados.map((s) => (
              <li key={s.numero}>
                <strong className="itens-grupo-nome">
                  {s.numero} &nbsp;{s.descricao.toUpperCase()}
                </strong>
                <dl>
                  <dt>Qtde solicitada</dt>
                  <dd>{s.quantidade ?? "—"}</dd>
                  <dt>Valor estimado (unitário)</dt>
                  <dd>{s.estimado != null ? moeda4(s.estimado) : "—"}</dd>
                </dl>
                <dl>
                  <dt>Valor ofertado (unitário)</dt>
                  <dd>{s.ofertado != null ? moeda4(s.ofertado) : "—"}</dd>
                  <dt>Valor negociado (unitário)</dt>
                  <dd>{s.negociado != null ? moeda4(s.negociado) : "—"}</dd>
                </dl>
              </li>
            ))}
          </ul>
        ) : (
          <p className="texto-fraco">O Compras.gov.br não mostrou os itens deste grupo agora.</p>
        )}
      </Estado>
    </div>
  );
}

// ---------- Chat do item ----------

/** Chat do item com uma empresa (a sua, em "Minha proposta", ou a de cada colocada, em "Todas as propostas"). */
function Chat({
  compra,
  item,
  cnpj,
  nomes,
  empresa,
  participante,
  podeEscrever,
  comTodas,
}: {
  compra: CompraAcomp;
  item: ItemAcomp;
  cnpj: string;
  nomes: Map<string, string>;
  empresa?: PropostaEmpresa;
  participante?: string;
  podeEscrever?: boolean;
  /** Botão "Visualizar todas as mensagens do item" (de todas as empresas), como na tela oficial. */
  comTodas?: boolean;
}) {
  const [todas, setTodas] = useState(false);
  const de = todas ? "" : (participante ?? empresa?.cnpj ?? "");
  const carga = useCarga(
    true,
    async () => {
      // O Compras.gov.br responde 404 quando não há mensagens com essa empresa no item.
      const pagina = async (n: number, participante = de) => {
        const query = `size=300&page=${n}&legadoAsp=false${participante ? `&identificadorParticipante=${participante}` : ""}`;
        const r = await pedir({ caminho: `/comprasnet-mensagem/v2/chat/${compra.chave}/itens/${item.numero}`, query, captcha: true }).catch((e) => {
          if ((e as { status?: number }).status === 404 || /404|não encontr|not found|nenhuma mensagem/i.test(mensagemDeErro(e))) return { dados: [] };
          throw e;
        });
        // Uma lista ou, desde 12/2026, um objeto { lista, pagination: { totalRecords } } (a tela oficial aceita os dois).
        // Antes só a lista era lida e o chat aparecia vazio ("Nenhuma mensagem neste item").
        const bruto = r.dados as unknown;
        const obj = bruto && typeof bruto === "object" ? (bruto as Record<string, unknown>) : {};
        const itens = Array.isArray(bruto)
          ? bruto
          : ((["lista", "mensagens", "content", "itens", "registros"].map((k) => obj[k]).find(Array.isArray) as unknown[] | undefined) ?? []);
        const pag = (obj.pagination ?? obj.paginacao) as { totalRecords?: number } | undefined;
        return { itens, total: typeof pag?.totalRecords === "number" ? pag.totalRecords : null };
      };
      let primeira = await pagina(0);
      let semFiltro = false;
      // Grupo (e às vezes item comum): com o filtro da empresa o Compras.gov.br pode devolver vazio mesmo com o
      // pregoeiro tendo falado com você. Sem o filtro ele devolve as mensagens que você pode ver (as suas, as do
      // pregoeiro para você e as públicas).
      if (!primeira.itens.length && de) {
        primeira = await pagina(0, "");
        semFiltro = true;
      }
      const lista = [...primeira.itens];
      // Se o Compras devolveu menos do que o total (página menor que a pedida), lê as próximas.
      for (let n = 1; n < 10 && primeira.total != null && lista.length < primeira.total; n++) {
        const p = await pagina(n, semFiltro ? "" : de);
        if (!p.itens.length) break;
        lista.push(...p.itens);
      }
      let mensagens = lista.map(lerMensagem).filter((m): m is MensagemAcomp => !!m);
      if (semFiltro && de) {
        // Só a conversa com esta empresa: dela, do pregoeiro para ela, do pregoeiro para todos e do sistema.
        mensagens = mensagens.filter((m) => m.remetente === de || m.destinatario === de || !m.destinatario || m.quem === "sistema");
      }
      if (!mensagens.length && item.numero < 0) {
        // Último recurso para grupos: as mensagens da compra já lidas pelo Acompanhamento (o Compras.gov.br às vezes
        // guarda as do grupo com o número sem o sinal).
        mensagens = (compra.mensagens ?? []).filter(
          (m) => (m.item === item.numero || m.item === Math.abs(item.numero)) && (!de || m.remetente === de || m.destinatario === de || !m.destinatario || m.quem === "sistema"),
        );
      }
      return mensagens.sort((a, b) => dataDe(a.dataHora) - dataDe(b.dataHora));
    },
    `${compra.chave}:${item.numero}:${de}`,
  );
  const [texto, setTexto] = useState("");
  const [enviando, setEnviando] = useState(false);
  const caixa = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (caixa.current) caixa.current.scrollTop = caixa.current.scrollHeight;
  }, [carga.dados]);

  const quem = (m: MensagemAcomp) => {
    if (m.quem === "sistema") return "Sistema";
    if (m.quem === "pregoeiro") {
      const para = m.destinatario ? (m.destinatario === cnpj ? "você" : nomes.get(m.destinatario) || cnpjFormatadoAcomp(m.destinatario)) : "";
      return para ? `Pregoeiro → ${para}` : "Pregoeiro";
    }
    if (!m.remetente || m.remetente === cnpj) return "Você";
    return nomes.get(m.remetente) || empresa?.empresa || cnpjFormatadoAcomp(m.remetente);
  };
  // Mesmo lado da tela oficial: pregoeiro à esquerda, fornecedor e sistema à direita.
  const lado = (m: MensagemAcomp) => (m.quem === "pregoeiro" ? "pregoeiro" : m.quem === "voce" && m.remetente && m.remetente !== cnpj ? "outra" : m.quem);

  async function enviar() {
    if (!texto.trim()) return;
    setEnviando(true);
    try {
      await ponte.mensagem(compra.chave, item.numero, texto.trim());
      setTexto("");
      avisar("Mensagem enviada ao pregoeiro.");
      carga.recarregar();
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    } finally {
      setEnviando(false);
    }
  }

  let dia = "";
  return (
    <Estado carregando={carga.carregando && !carga.dados} erro={carga.erro} recarregar={carga.recarregar}>
      <div className="chat-compras" ref={caixa}>
        {(carga.dados ?? []).length === 0 ? (
          <p className="texto-fraco pequeno">Nenhuma mensagem neste item.</p>
        ) : (
          (carga.dados ?? []).map((m) => {
            const d = m.dataHora ? new Date(dataDe(m.dataHora)).toLocaleDateString("pt-BR") : "";
            const mostrarDia = d && d !== dia;
            dia = d || dia;
            return (
              <div key={m.id} className="linha-chat">
                {mostrarDia && <span className="dia-chat">{d}</span>}
                <div className={`msg-compras ${lado(m)}`}>
                  <span className="quem-acomp">{quem(m)}</span>
                  <span>{m.texto}</span>
                  <span className="hora-chat">{hora(m.dataHora)}</span>
                </div>
              </div>
            );
          })
        )}
      </div>
      {podeEscrever && (
        <>
          <div className="enviar-compras cn-enviar">
            <textarea
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              placeholder="Nova mensagem"
              rows={2}
              maxLength={2000}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) enviar();
              }}
            />
            <div className="cn-botoes-chat">
              {comTodas && (
                <button className="botao secundario" onClick={() => setTodas((v) => !v)}>
                  {todas ? "Visualizar só as minhas mensagens" : "Visualizar todas as mensagens do item"}
                </button>
              )}
              <button className="botao acento" onClick={enviar} disabled={enviando || !texto.trim()}>
                {enviando ? <Loader2 className="girando" /> : <Send />} Enviar mensagem
              </button>
            </div>
          </div>
          <p className="texto-fraco pequeno">O Compras.gov.br só aceita mensagem quando o pregoeiro abre a conversa para você (por exemplo, numa convocação).</p>
        </>
      )}
    </Estado>
  );
}

// ---------- Anexos ----------

function ListaAnexos({
  anexos,
  obter,
  excluir,
  vazio = "Nenhum anexo enviado.",
}: {
  anexos: AnexoCompras[];
  obter: (a: AnexoCompras) => Promise<ArquivoCompras>;
  excluir?: (a: AnexoCompras) => Promise<void>;
  vazio?: string;
}) {
  const [ocupado, setOcupado] = useState("");
  const [vendo, setVendo] = useState<AnexoCompras | null>(null);
  if (!anexos.length) return <p className="texto-fraco pequeno">{vazio}</p>;
  const fazer = async (a: AnexoCompras, f: (a: AnexoCompras) => Promise<void>) => {
    setOcupado(a.id || a.url);
    try {
      await f(a);
    } catch (e) {
      avisar(textoErroAnexo(mensagemDeErro(e)), "erro");
    } finally {
      setOcupado("");
    }
  };
  return (
    <>
      <ul className="anexos-compras">
        {anexos.map((a) => (
          <li key={a.id || a.url}>
            <button className="nome-anexo-compras botao-link sem-margem" onClick={() => setVendo(a)} title={`Ver ${a.nome}`}>
              {a.nome}
            </button>
            <span className="texto-fraco pequeno">{dataHora(a.dataHora)}</span>
            <button className="botao-icone" aria-label={`Ver ${a.nome}`} title="Ver sem baixar" disabled={!!ocupado} onClick={() => setVendo(a)}>
              <Eye size={15} />
            </button>
            <button className="botao-icone" aria-label={`Baixar ${a.nome}`} title="Baixar" disabled={!!ocupado} onClick={() => fazer(a, async (x) => salvarArquivo(await obter(x), x.nome))}>
              {ocupado === (a.id || a.url) ? <Loader2 className="girando" size={15} /> : <Download size={15} />}
            </button>
            {excluir && (
              <button className="botao-icone" aria-label={`Excluir ${a.nome}`} disabled={!!ocupado} onClick={() => fazer(a, excluir)}>
                <Trash2 size={15} />
              </button>
            )}
          </li>
        ))}
      </ul>
      {vendo && <JanelaAnexo anexo={vendo} obter={obter} aoFechar={() => setVendo(null)} />}
    </>
  );
}

/** Mostra o anexo numa janela por cima (PDF, imagem, texto e .zip); os outros formatos dá para baixar dali. */
function JanelaAnexo({ anexo, obter, aoFechar }: { anexo: AnexoCompras; obter: (a: AnexoCompras) => Promise<ArquivoCompras>; aoFechar: () => void }) {
  const [conteudo, setConteudo] = useState<Conteudo | null>(null);
  const [erro, setErro] = useState("");
  const [vez, setVez] = useState(0);
  useEffect(() => {
    const urls: string[] = [];
    let vivo = true;
    setErro("");
    obter(anexo)
      .then((r) => {
        if (!r.base64) throw new Error("O Compras.gov.br não devolveu o arquivo.");
        const bytes = Uint8Array.from(atob(r.base64), (c) => c.charCodeAt(0));
        const nome = r.nome && r.nome !== "arquivo" ? r.nome : anexo.nome;
        if (vivo) setConteudo(montarConteudo(nome, bytes, urls));
      })
      .catch((e) => vivo && setErro(mensagemDeErro(e)));
    return () => {
      vivo = false;
      urls.forEach((u) => URL.revokeObjectURL(u));
    };
  }, [anexo, obter, vez]);
  return (
    <Modal titulo={anexo.nome} aoFechar={aoFechar} largo>
      <div className="janela-anexo">
        {erro ? (
          <div className="erro-anexo">
            <p className="alerta erro">{textoErroAnexo(erro)}</p>
            <button className="botao secundario pequeno" onClick={() => setVez((v) => v + 1)}>
              <RefreshCw size={14} /> Tentar de novo
            </button>
          </div>
        ) : !conteudo ? (
          <p className="texto-suave carregando-marcas">
            <Loader2 className="girando" size={16} /> Abrindo o arquivo do Compras.gov.br…
          </p>
        ) : (
          <Visor conteudo={conteudo} />
        )}
      </div>
    </Modal>
  );
}

function EnviarArquivo({ rotulo, desativado, confirmar, enviar }: { rotulo: string; desativado?: boolean; confirmar: (nome: string) => string; enviar: (arquivo: { nome: string; tipo: string; base64: string }) => Promise<void> }) {
  const [enviando, setEnviando] = useState(false);
  return (
    <label className={`botao acento pequeno ${enviando || desativado ? "desativado" : ""}`} title={desativado ? "Para enviar o arquivo é necessário estar ciente dos termos do anexo" : ""}>
      {enviando ? <Loader2 className="girando" /> : <FileUp />} {enviando ? "Enviando…" : rotulo}
      <input
        type="file"
        hidden
        disabled={enviando || desativado}
        onChange={async (e) => {
          const f = e.target.files?.[0];
          e.target.value = "";
          if (!f || !window.confirm(confirmar(f.name))) return;
          setEnviando(true);
          try {
            await enviar(await lerArquivo(f));
            avisar("Arquivo enviado ao Compras.gov.br.");
          } catch (x) {
            avisar(mensagemDeErro(x), "erro");
          } finally {
            setEnviando(false);
          }
        }}
      />
    </label>
  );
}

/** Anexos de uma empresa no item, como o site logado lista ("participacao/{cnpj}/anexos", em páginas); a tela pública é a reserva. */
async function anexosDaEmpresa(compra: CompraAcomp, numeroItem: number, cnpjEmpresa: string) {
  try {
    const todos: AnexoCompras[] = [];
    for (let pagina = 0; pagina < 10; pagina++) {
      const lidos = lerAnexos((await pedir({ caminho: `${FE}/v1/compras/${compra.chave}/itens/${numeroItem}/participacao/${cnpjEmpresa}/anexos`, captcha: false, query: `pagina=${pagina}&tamanhoPagina=20` })).dados);
      todos.push(...lidos);
      if (lidos.length < 20) break;
    }
    return todos;
  } catch {
    return lerAnexos((await pedir({ caminho: `${FE}/public/v1/compras/${compra.chave}/itens/${numeroItem}/participacoes/${cnpjEmpresa}/anexos`, captcha: true })).dados);
  }
}

type ArquivoCompras = { base64?: string; nome?: string; tipo?: string };

/** Busca o arquivo de um anexo (para ver ou baixar). */
const obterAnexo = async (compra: CompraAcomp, item: ItemAcomp, cnpjEmpresa: string, a: AnexoCompras): Promise<ArquivoCompras> => {
  if (a.url) return pedir({ url: a.url });
  // O site logado baixa o anexo de qualquer empresa por "participacao/{cnpj}" (pelo nome guardado); a tela pública
  // (com captcha) é a reserva. Em compras antigas o Compras às vezes só acha o arquivo por outro identificador
  // (id ou sequencial) e responde "No message available" pelo nome: tenta cada um antes de desistir.
  const chaves = (a.alternativas?.length ? a.alternativas : [a.id]).slice(0, 3);
  let ultimo: unknown = new Error("O Compras.gov.br não devolveu o arquivo.");
  for (const chave of chaves) {
    const id = encodeURIComponent(chave);
    const rotas = [
      { caminho: `${FE}/v2/compras/${compra.chave}/itens/${item.numero}/participacao/${cnpjEmpresa}/anexos/${id}`, captcha: false },
      { caminho: `${FE}/public/v2/compras/${compra.chave}/itens/${item.numero}/participacoes/${cnpjEmpresa}/anexos/${id}`, captcha: true },
    ];
    for (const r of rotas) {
      try {
        const arquivo = await pedir({ ...r, baixar: true });
        if (arquivo.base64) return arquivo;
      } catch (e) {
        ultimo = e;
      }
    }
  }
  throw ultimo;
};

/** Erro ao abrir um anexo, em português: "No message available" é o erro genérico do servidor do Compras. */
export function textoErroAnexo(mensagem: string) {
  if (/no message available|internal server error|50\d/i.test(mensagem))
    return "O Compras.gov.br não entregou este arquivo agora (erro interno do site dele). Tente de novo em alguns segundos; se continuar, o arquivo só abre pela tela do Compras.gov.br.";
  if (/40[34]|não encontr|not found/i.test(mensagem)) return "O Compras.gov.br não encontrou este arquivo (ele pode ter sido substituído ou excluído pela empresa).";
  return `Não consegui abrir este anexo agora. O Compras.gov.br respondeu: “${mensagem}”.`;
}

type ArquivoQuadro = { id: number; nome: string; categoria: string | null; tamanho?: number | null; tipo_mime?: string | null };

/** Escolhe arquivos que já estão na licitação do quadro (a proposta gerada, o .zip dos documentos de habilitação...)
 *  e envia ao Compras.gov.br como anexos do item, um de cada vez. */
function ArquivosDaLicitacao({
  chave,
  numeroItem,
  enviar,
  aoTerminar,
  aoFechar,
}: {
  chave: string;
  numeroItem: number | string;
  enviar: (arquivo: { nome: string; tipo: string; base64: string }) => Promise<void>;
  aoTerminar: () => void;
  aoFechar: () => void;
}) {
  const [estado, setEstado] = useState<{ carregando: boolean; erro: string; arquivos: ArquivoQuadro[]; licitacao: number | null }>({ carregando: true, erro: "", arquivos: [], licitacao: null });
  const [marcados, setMarcados] = useState<Set<number>>(new Set());
  const [enviando, setEnviando] = useState("");
  useEffect(() => {
    let vivo = true;
    (async () => {
      const id = await licitacaoDaCompra(chave);
      if (!id) throw new Error("Esta compra não está no quadro de licitações (mesma UASG, número e ano). Adicione a licitação ao quadro para usar os arquivos dela.");
      const ficha = await api<{ arquivos: ArquivoQuadro[] }>(`/licitacoes/${id}`);
      // Proposta e Habilitação primeiro (o que costuma ir nos anexos), depois o resto; o edital por último.
      const ordem = (a: ArquivoQuadro) => (a.categoria === "Proposta" ? 0 : a.categoria === "Habilitação" ? 1 : a.categoria === "Edital" ? 3 : 2);
      const arquivos = [...(ficha.arquivos ?? [])].sort((a, b) => ordem(a) - ordem(b) || a.nome.localeCompare(b.nome, "pt-BR"));
      if (vivo) setEstado({ carregando: false, erro: "", arquivos, licitacao: id });
    })().catch((e) => vivo && setEstado({ carregando: false, erro: mensagemDeErro(e), arquivos: [], licitacao: null }));
    return () => {
      vivo = false;
    };
  }, [chave]);
  const alternar = (id: number) =>
    setMarcados((m) => {
      const n = new Set(m);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  async function enviarMarcados() {
    const lista = estado.arquivos.filter((a) => marcados.has(a.id));
    if (!lista.length) return;
    if (!window.confirm(`Enviar ${lista.length} arquivo(s) ao Compras.gov.br como anexos do item ${numeroItem}?\n\n${lista.map((a) => `• ${nomeParaCompras(a.nome)}`).join("\n")}`)) return;
    let feitos = 0;
    try {
      for (const a of lista) {
        setEnviando(`Enviando ${feitos + 1} de ${lista.length}: ${a.nome}`);
        const r = await fetch(`/api/arquivos/${a.id}?baixar=1`, { credentials: "same-origin" });
        if (!r.ok) throw new Error(`Não consegui abrir "${a.nome}" na licitação (${r.status}).`);
        const blob = await r.blob();
        await enviar(await lerArquivo(new File([blob], a.nome, { type: a.tipo_mime || blob.type || "application/octet-stream" })));
        feitos++;
      }
      avisar(`${feitos} arquivo(s) enviados ao Compras.gov.br. Confira a lista e, quando terminar, clique em Encerrar envio de anexos.`);
      aoTerminar();
      aoFechar();
    } catch (e) {
      avisar(`${feitos ? `${feitos} enviado(s); ` : ""}${mensagemDeErro(e)}`, "erro");
      if (feitos) aoTerminar();
    } finally {
      setEnviando("");
    }
  }
  return (
    <div className="arquivos-da-licitacao">
      <div className="arquivos-da-licitacao-topo">
        <strong>Arquivos da licitação</strong>
        <button type="button" className="botao-link" onClick={aoFechar} disabled={!!enviando}>
          Fechar
        </button>
      </div>
      {estado.carregando ? (
        <EsqueletoLinhas linhas={4} rotulo="Buscando os arquivos da licitação" />
      ) : estado.erro ? (
        <p className="alerta erro pequeno">{estado.erro}</p>
      ) : !estado.arquivos.length ? (
        <p className="texto-fraco pequeno">A licitação não tem arquivos. Gere a proposta ou junte os documentos de habilitação na aba Arquivos dela.</p>
      ) : (
        <>
          <ul>
            {estado.arquivos.map((a) => {
              const limpo = nomeParaCompras(a.nome);
              return (
                <li key={a.id}>
                  <label>
                    <input type="checkbox" checked={marcados.has(a.id)} onChange={() => alternar(a.id)} disabled={!!enviando} />
                    <span>
                      {a.nome}
                      {a.categoria && <span className="selo-categoria-anexo">{a.categoria}</span>}
                      {limpo !== a.nome && <small className="texto-fraco"> vai como “{limpo}”</small>}
                    </span>
                  </label>
                </li>
              );
            })}
          </ul>
          <div className="linha-acoes">
            <button type="button" className="botao acento pequeno" disabled={!marcados.size || !!enviando} onClick={enviarMarcados}>
              {enviando ? <Loader2 className="girando" /> : <FileUp />} {enviando || `Enviar ${marcados.size || ""} selecionado(s)`}
            </button>
            {estado.licitacao && (
              <a className="botao-link pequeno" href={`/licitacoes/${estado.licitacao}`} target="_blank" rel="noreferrer">
                Abrir a licitação
              </a>
            )}
          </div>
        </>
      )}
    </div>
  );
}

function MeusAnexos({ compra, item, cnpj, convocado }: { compra: CompraAcomp; item: ItemAcomp; cnpj: string; convocado: boolean }) {
  const caminho = `${FE}/v1/compras/${compra.chave}/itens/${item.numero}/participacao/${cnpj}/anexos`;
  const carga = useCarga(
    !!cnpj,
    async () => {
      // Como a tela oficial: em páginas (todos os anexos do item, da fase de propostas e das convocações).
      const todos: AnexoCompras[] = [];
      for (let pagina = 0; pagina < 10; pagina++) {
        const lidos = lerAnexos((await pedir({ caminho, captcha: false, query: `pagina=${pagina}&tamanhoPagina=20` })).dados);
        todos.push(...lidos);
        if (lidos.length < 20) break;
      }
      return todos;
    },
    `meus-anexos:${caminho}`,
  );
  const [ciente, setCiente] = useState(false);
  const [encerrando, setEncerrando] = useState(false);
  const [encerrado, setEncerrado] = useState(false);
  const [escolhendo, setEscolhendo] = useState(false);
  const enviarAnexo = async (arquivo: { nome: string; tipo: string; base64: string }) => {
    await pedir({ metodo: "POST", caminho, arquivo });
  };
  // "Encerrar envio de anexos", como o botão da tela oficial: avisa o pregoeiro que você terminou (depois disso os
  // anexos não podem mais ser trocados nesta convocação).
  async function encerrarEnvio() {
    const qtd = (carga.dados ?? []).length;
    const pergunta = qtd
      ? `Encerrar o envio de anexos do item ${item.numero}?\n\nO pregoeiro é avisado de que você terminou e os anexos desta convocação não podem mais ser trocados.`
      : "Deseja encerrar o envio de anexos sem adicionar nenhum arquivo?";
    if (!window.confirm(pergunta)) return;
    setEncerrando(true);
    try {
      await pedir({ metodo: "PUT", caminho: `${FE}/v1/compras/${compra.chave}/itens/${item.numero}/participacoes/convocacoes-anexos/situacoes` });
      setEncerrado(true);
      avisar("Envio de anexos encerrado: o pregoeiro foi avisado no Compras.gov.br.");
      carga.recarregar();
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    } finally {
      setEncerrando(false);
    }
  }
  if (!cnpj) return <p className="texto-fraco">Entre no Compras.gov.br para ver os seus anexos.</p>;
  return (
    <>
      {convocado && encerrado ? (
        <p className="texto-verde pequeno">Envio de anexos encerrado neste item: o pregoeiro foi avisado.</p>
      ) : convocado ? (
        <div className="termo-anexos">
          <p>É necessário o registro de ciência sobre o acesso irrestrito às informações para iniciar o envio de anexo.</p>
          <p>
            Declaro ciência de que todos os documentos e informações apresentados relacionados a este procedimento de contratação serão divulgados com acesso irrestrito
            para consulta pública no sistema. Dessa forma, documentos pessoais serão inseridos exclusivamente no SICAF, nos termos da Instrução Normativa vigente.
          </p>
          <label className="ciente-anexos">
            <input type="checkbox" checked={ciente} onChange={(e) => setCiente(e.target.checked)} /> Ciente
          </label>
          <div className="linha-acoes">
            <EnviarArquivo
              rotulo="Anexar arquivo"
              desativado={!ciente}
              confirmar={(n) => `Enviar "${n}" ao Compras.gov.br como anexo do item ${item.numero}?`}
              enviar={async (arquivo) => {
                await enviarAnexo(arquivo);
                carga.recarregar();
              }}
            />
            <button type="button" className="botao secundario pequeno" disabled={!ciente} onClick={() => setEscolhendo(true)} title={ciente ? "" : "Marque Ciente para enviar"}>
              <FolderOpen /> Escolher dos arquivos da licitação
            </button>
            <span className="texto-fraco pequeno">PDF, DOC, XLS, ZIP e outros, até 30 MB cada.</span>
          </div>
          <div className="linha-acoes encerrar-anexos">
            <button type="button" className="botao acento" disabled={encerrando} onClick={encerrarEnvio}>
              {encerrando ? <Loader2 className="girando" /> : <Send />} Encerrar envio de anexos
            </button>
            <span className="texto-fraco pequeno">Depois de anexar tudo, encerre o envio: é assim que o pregoeiro fica sabendo que você terminou.</span>
          </div>
          {escolhendo && (
            <ArquivosDaLicitacao
              chave={compra.chave}
              numeroItem={item.numero}
              enviar={enviarAnexo}
              aoTerminar={() => carga.recarregar()}
              aoFechar={() => setEscolhendo(false)}
            />
          )}
        </div>
      ) : (
        <p className="texto-fraco pequeno">O envio de anexos só fica liberado quando o pregoeiro convoca você neste item.</p>
      )}
      <Estado carregando={carga.carregando} erro={carga.erro} recarregar={carga.recarregar}>
        <ListaAnexos
          anexos={carga.dados ?? []}
          obter={(a) => obterAnexo(compra, item, cnpj, a)}
          excluir={
            convocado
              ? async (a) => {
                  if (!window.confirm(`Excluir "${a.nome}" do Compras.gov.br?`)) return;
                  await pedir({ metodo: "DELETE", caminho: `${caminho}/${encodeURIComponent(a.id)}` });
                  carga.recarregar();
                }
              : undefined
          }
        />
      </Estado>
    </>
  );
}

function AnexosEmpresa({ compra, item, empresa, aoContar }: { compra: CompraAcomp; item: ItemAcomp; empresa: PropostaEmpresa; aoContar?: (n: number) => void }) {
  const caminho = `/v1/compras/${compra.chave}/itens/${item.numero}/participacoes/${empresa.cnpj}/anexos`;
  const carga = useCarga(true, () => anexosDaEmpresa(compra, item.numero, empresa.cnpj), caminho);
  useEffect(() => {
    if (carga.dados) aoContar?.(carga.dados.length);
  }, [carga.dados, aoContar]);
  return (
    <Estado carregando={carga.carregando} erro={carga.erro} recarregar={carga.recarregar}>
      <ListaAnexos anexos={carga.dados ?? []} obter={(a) => obterAnexo(compra, item, empresa.cnpj, a)} />
    </Estado>
  );
}

// ---------- Diligências ----------

const SITUACAO_DILIGENCIA: Record<string, string> = { A: "Em andamento", E: "Encerrada", C: "Cancelada", EM_ANDAMENTO: "Em andamento", ENCERRADA: "Encerrada", CANCELADA: "Cancelada" };

interface Diligencia {
  id: string;
  situacao: string;
  motivo: string;
  criadaEm: string;
  encerradaEm: string;
  prazoAnexos: string;
  pedeAnexos: boolean;
}

function lerDiligencias(dados: unknown): Diligencia[] {
  const lista = Array.isArray(dados) ? dados : dados && typeof dados === "object" ? [dados] : [];
  return (lista as Record<string, unknown>[]).map((d, i) => ({
    id: String(d.id ?? d.sequencial ?? i + 1),
    situacao: SITUACAO_DILIGENCIA[String(d.situacao ?? "")] ?? String(d.situacao ?? ""),
    motivo: String(d.motivo ?? d.descricao ?? d.texto ?? ""),
    criadaEm: String(d.dataHoraCriacao ?? d.dataHoraInicio ?? ""),
    encerradaEm: String(d.dataHoraEncerramento ?? ""),
    prazoAnexos: String(d.dataHoraLimiteEnvioAnexos ?? d.dataHoraLimite ?? ""),
    pedeAnexos: String(d.situacaoUltimaSolicitacaoAnexos ?? "") === "S",
  }));
}

function Diligencias({ compra, item, cnpj, podeEnviar }: { compra: CompraAcomp; item: ItemAcomp; cnpj: string; podeEnviar?: boolean }) {
  const base = `${FE}/v1/compras/${compra.chave}/itens/${item.numero}/participacoes/${cnpj}/diligencias`;
  const carga = useCarga(!!cnpj, async () => lerDiligencias((await pedir({ caminho: base, captcha: true })).dados), base);
  const [aberta, setAberta] = useState<string | null>(null);
  if (!cnpj) return null;
  const lista = carga.dados ?? [];
  return (
    <Estado carregando={carga.carregando} erro={carga.erro} recarregar={carga.recarregar}>
      {lista.length === 0 ? (
        <p className="texto-fraco pequeno">Nenhuma diligência neste item.</p>
      ) : (
        <ul className="diligencias-compras">
          {lista.map((d) => (
            <li key={d.id} className={d.situacao === "Em andamento" ? "andamento" : ""}>
              <button className="linha-diligencia" onClick={() => setAberta(aberta === d.id ? null : d.id)} aria-expanded={aberta === d.id}>
                <span>
                  <strong>{d.motivo || `Diligência ${d.id}`}</strong>
                  <small className="texto-fraco">
                    {[d.criadaEm && `Aberta em ${dataHora(d.criadaEm)}`, d.prazoAnexos && `Prazo dos anexos ${dataHora(d.prazoAnexos)}`, d.encerradaEm && `Encerrada em ${dataHora(d.encerradaEm)}`]
                      .filter(Boolean)
                      .join(" · ")}
                  </small>
                </span>
                {d.situacao && <span className={`chip ${d.situacao === "Em andamento" ? "amarelo" : "cinza"}`}>{d.situacao}</span>}
                <ChevronDown size={16} className="seta-todas" />
              </button>
              {aberta === d.id && <DetalheDiligencia base={base} compra={compra} item={item} cnpj={cnpj} id={d.id} />}
            </li>
          ))}
        </ul>
      )}
      {podeEnviar && (
        <div className="linha-acoes">
          <EnviarArquivo
            rotulo="Enviar documento da diligência"
            confirmar={(n) => `Enviar "${n}" ao Compras.gov.br como resposta à diligência do item ${item.numero}?`}
            enviar={async (arquivo) => {
              await pedir({ metodo: "POST", caminho: `${base}/anexos-participante`, arquivo });
              carga.recarregar();
            }}
          />
        </div>
      )}
    </Estado>
  );
}

function DetalheDiligencia({ base, compra, item, cnpj, id }: { base: string; compra: CompraAcomp; item: ItemAcomp; cnpj: string; id: string }) {
  const carga = useCarga(true, async () => obj((await pedir({ caminho: `${base}/${id}`, captcha: true })).dados), `${base}/${id}`);
  const d = carga.dados ?? {};
  const obter = (origem: "governo" | "participante") => async (a: AnexoCompras): Promise<ArquivoCompras> => {
    if (a.url) return pedir({ url: a.url });
    const caminho = `${FE}/v2/compras/${compra.chave}/itens/${item.numero}/participacoes/${cnpj}/diligencias/anexos-${origem}/${encodeURIComponent(a.id)}`;
    return pedir({ caminho, captcha: true, baixar: true });
  };
  return (
    <div className="detalhe-diligencia">
      <Estado carregando={carga.carregando} erro={carga.erro} recarregar={carga.recarregar}>
        {typeof d.analise === "string" && d.analise && (
          <p>
            <b>Análise:</b> {d.analise}
          </p>
        )}
        {typeof d.conclusao === "string" && d.conclusao && (
          <p>
            <b>Conclusão:</b> {d.conclusao}
          </p>
        )}
        <span className="texto-suave pequeno">Arquivos do pregoeiro</span>
        <ListaAnexos anexos={lerAnexos(d.anexosGoverno ?? [])} obter={obter("governo")} vazio="Nenhum arquivo do pregoeiro." />
        <span className="texto-suave pequeno">Arquivos que você enviou</span>
        <ListaAnexos anexos={lerAnexos(d.anexosParticipante ?? [])} obter={obter("participante")} vazio="Nenhum arquivo enviado." />
      </Estado>
    </div>
  );
}

const obj = (v: unknown): Record<string, unknown> => (v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

// ---------- Todos os participantes ----------

function TodasPropostas({
  compra,
  item,
  cnpj,
  lista,
  iniciais,
  nomes,
  analise,
  extras = [],
  carregandoExtras = false,
}: {
  compra: CompraAcomp;
  item: ItemAcomp;
  cnpj: string;
  lista: PropostaEmpresa[];
  iniciais: boolean;
  nomes: Map<string, string>;
  analise: ReturnType<typeof analisarPropostas>;
  /** Empresas desclassificadas antes da disputa (só aparecem nas propostas iniciais). */
  extras?: PropostaEmpresa[];
  carregandoExtras?: boolean;
}) {
  const [aberta, setAberta] = useState<string | null>(null);
  const [anexos, setAnexos] = useState<Record<string, number | "lendo" | "erro">>({});
  const [conferindo, setConferindo] = useState(false);
  const minhaPos = lista.findIndex((p) => p.cnpj === cnpj);
  const aFrente = (minhaPos > 0 ? lista.slice(0, minhaPos) : []).filter((p) => p.cnpj && !p.desclassificada).slice(0, 10);
  // O Compras.gov.br já diz quantos anexos cada empresa mandou; só confere um a um se não disser.
  const qtdAnexos = (p: PropostaEmpresa) => (typeof anexos[p.cnpj] === "number" ? (anexos[p.cnpj] as number) : p.quantidadeAnexos);
  const semContagem = aFrente.filter((p) => p.quantidadeAnexos == null && typeof anexos[p.cnpj] !== "number");

  async function conferirAnexos() {
    setConferindo(true);
    for (const p of semContagem) {
      setAnexos((a) => ({ ...a, [p.cnpj]: "lendo" }));
      try {
        const lidos = await anexosDaEmpresa(compra, item.numero, p.cnpj);
        setAnexos((a) => ({ ...a, [p.cnpj]: lidos.length }));
      } catch {
        setAnexos((a) => ({ ...a, [p.cnpj]: "erro" }));
      }
    }
    setConferindo(false);
  }
  const conhecidas = aFrente.filter((p) => qtdAnexos(p) != null);
  const semAnexos = conhecidas.filter((p) => qtdAnexos(p) === 0);

  const linha = (p: PropostaEmpresa, i: number, posicao?: string) => {
          const minha = !!cnpj && p.cnpj === cnpj;
          // Conversa do pregoeiro com esta empresa no item (das mensagens da licitação, sem pedir de novo).
          const msgs = compra.mensagens.filter((m) => m.item === item.numero && !!p.cnpj && (m.destinatario === p.cnpj || m.remetente === p.cnpj));
          const conversa = { total: msgs.length, ultima: [...msgs].reverse().find((m) => m.quem === "pregoeiro") ?? null };
          const chave = p.cnpj || String(i);
          const aberto = aberta === chave;
          const n = anexos[p.cnpj] === "lendo" ? "lendo" : qtdAnexos(p);
          return (
            <li key={chave} className={`cn-proposta ${minha ? "minha" : ""} ${p.desclassificada ? "fora" : ""} ${aberto ? "aberta" : ""}`}>
              <button className="linha-todas cn-linha-proposta" onClick={() => setAberta(aberto ? null : chave)} aria-expanded={aberto}>
                <span className="cn-col-cnpj">
                  <b>
                    <span className="cn-posicao">{posicao ?? `${p.colocacao ?? i + 1}º`}</span> {cnpjFormatadoAcomp(p.cnpj)}
                  </b>
                  {p.meEpp && <small className="cn-meepp">ME/EPP</small>}
                  {p.desclassificada ? (
                    <small className="cn-status">{p.situacao || "Desclassificada"}</small>
                  ) : p.situacao ? (
                    <small className="cn-status ok">{p.situacao}</small>
                  ) : null}
                </span>
                <span className="cn-col-nome">
                  <b>
                    {p.empresa} {minha && <span className="chip azul">Você</span>}
                  </b>
                  <small>{[p.uf, p.marca && `${p.marca}${p.modelo ? ` ${p.modelo}` : ""}`].filter(Boolean).join(" · ")}</small>
                  {p.desclassificada && p.motivo && <small className="texto-vermelho">Motivo: {resumir(p.motivo, 140)}</small>}
                  {conversa.ultima && (
                    <small className="previa-conversa">
                      <MessageSquare size={11} /> Pregoeiro: “{resumir(conversa.ultima.texto, 110)}”
                    </small>
                  )}
                </span>
                <span className="cn-col-valores">
                  <small>Valor ofertado (unitário)</small>
                  <b>{moeda4(p.valorOfertado ?? p.valor)}</b>
                  <small>Valor negociado (unitário)</small>
                  <b>{p.valorNegociado != null ? moeda4(p.valorNegociado) : "-"}</b>
                </span>
                <span className="chips-todas">
                  {p.pendencias.map((x) => (
                    <span key={x.tipo} className="chip amarelo">
                      {x.rotulo}
                    </span>
                  ))}
                  {conversa.total > 0 && (
                    <span className="chip azul" title="Mensagens do pregoeiro com esta empresa neste item">
                      <MessageSquare size={11} /> {conversa.total}
                    </span>
                  )}
                  {n === "lendo" && <Loader2 className="girando" size={13} />}
                  {n === 0 && <span className="chip vermelho">Sem anexos</span>}
                  {typeof n === "number" && n > 0 && (
                    <span className="chip cinza">
                      <Paperclip size={11} /> {n}
                    </span>
                  )}
                </span>
                <ChevronDown className="seta-todas" size={18} />
              </button>
              {aberto && (
                <div className="detalhe-empresa cn-secoes">
                  <Secao titulo="Chat" aberta>
                    {() => <Chat compra={compra} item={item} cnpj={cnpj} nomes={nomes} empresa={p} participante={p.cnpj} />}
                  </Secao>
                  <Secao titulo="Proposta">{() => <DadosProposta p={p} quantidadeItem={item.quantidade} grupo={{ compra, numero: item.numero }} />}</Secao>
                  <Secao titulo="Anexos">
                    {() =>
                      minha ? (
                        <MeusAnexos compra={compra} item={item} cnpj={cnpj} convocado={false} />
                      ) : (
                        <AnexosEmpresa compra={compra} item={item} empresa={p} aoContar={(c) => setAnexos((a) => (a[p.cnpj] === c ? a : { ...a, [p.cnpj]: c }))} />
                      )
                    }
                  </Secao>
                  <Secao titulo="Diligências">{() => <Diligencias compra={compra} item={item} cnpj={p.cnpj} />}</Secao>
                </div>
              )}
            </li>
          );
  };

  if (!lista.length && !extras.length) return <p className="texto-fraco">O Compras.gov.br ainda não mostra as propostas deste item (elas aparecem depois da disputa).</p>;
  return (
    <div className="painel-compras">
      <div className="resumo-todos">
        <span>
          <strong>{lista.length + extras.length}</strong> propostas
        </span>
        <span>
          <strong>{(analise?.desclassificadas ?? 0) + extras.length}</strong> desclassificadas
        </span>
        {minhaPos >= 0 && (
          <span>
            Você: <strong>{lista[minhaPos].colocacao ?? minhaPos + 1}º</strong>
            {analise?.posicaoValida ? ` · ${analise.posicaoValida}ª entre as válidas` : ""}
          </span>
        )}
        {iniciais && <span className="texto-fraco">Propostas iniciais (antes da disputa)</span>}
      </div>
      {aFrente.length > 0 && (
        <div className="conferir-anexos">
          {semContagem.length > 0 && (
            <button className="botao secundario pequeno" onClick={conferirAnexos} disabled={conferindo}>
              {conferindo ? <Loader2 className="girando" /> : <Paperclip />} Conferir anexos de quem está à sua frente
            </button>
          )}
          {conhecidas.length === aFrente.length && (
            <span className={semAnexos.length ? "texto-verde" : "texto-suave"}>
              {semAnexos.length
                ? aFrente.length === 1
                  ? "A empresa à sua frente não enviou anexos: se o edital exige, ela tende a ser recusada e você sobe."
                  : `${semAnexos.length} de ${aFrente.length} empresas à sua frente não enviaram anexos: se o edital exige, elas tendem a ser recusadas e você sobe.`
                : aFrente.length === 1
                  ? "A empresa à sua frente enviou anexos."
                  : "Todas as empresas à sua frente enviaram anexos."}
            </span>
          )}
        </div>
      )}
      <ol className="todas-propostas">
        {lista.map((p, i) => linha(p, i))}
      </ol>
      {extras.length > 0 && (
        <>
          <h5 className="titulo-extras">
            Desclassificadas antes da disputa <span className="texto-fraco">({extras.length}) · na análise das propostas</span>
          </h5>
          <ol className="todas-propostas">{extras.map((p, i) => linha(p, i, "—"))}</ol>
        </>
      )}
      {carregandoExtras && (
        <p className="texto-fraco pequeno">
          <Loader2 className="girando" size={13} /> Conferindo as propostas desclassificadas antes da disputa…
        </p>
      )}
    </div>
  );
}

// ---------- Lances ----------

interface LanceItem {
  valor: number | null;
  dataHora: string;
  cnpj: string;
  excluido: boolean;
  melhorDoParticipante: boolean;
}

/** Lances do item como a tela "Lances" do Compras.gov.br (em páginas; o fornecedor consulta com captcha). */
async function lerLancesDoItem(caminho: string, paginas = 5): Promise<LanceItem[]> {
  const todos: LanceItem[] = [];
  for (let pagina = 0; pagina < paginas; pagina++) {
    const query = `pagina=${pagina}&tamanhoPagina=100`;
    const r = await pedir({ caminho, query, captcha: true }).catch(() => pedir({ caminho, query, captcha: false }));
    const lista = Array.isArray(r.dados) ? (r.dados as Record<string, unknown>[]) : [];
    for (const l of lista) {
      const v = l.valor && typeof l.valor === "object" ? (l.valor as Record<string, unknown>) : null;
      const num = (x: unknown) => (typeof x === "number" ? x : typeof x === "string" && x.trim() !== "" && !Number.isNaN(Number(x)) ? Number(x) : null);
      const part = l.participante && typeof l.participante === "object" ? (l.participante as Record<string, unknown>) : {};
      todos.push({
        valor: v ? (num(v.valorCalculado) ?? num((v.valorCalculado as Record<string, unknown> | undefined)?.valorUnitario) ?? num(v.valorInformado)) : num(l.valor ?? l.valorInformado ?? l.valorCalculado),
        dataHora: String(l.dataHoraInclusao ?? l.dataHora ?? l.dataHoraLance ?? l.dataHoraEnvio ?? ""),
        cnpj: idEmpresa(l.identificacaoParticipante ?? l.identificacao ?? part.identificacao),
        excluido: l.excluido === true,
        melhorDoParticipante: l.melhorDoParticipante === true,
      });
    }
    if (lista.length < 100) break;
  }
  return todos;
}

function Lances({ compra, item, cnpj, nomes }: { compra: CompraAcomp; item: ItemAcomp; cnpj: string; nomes: Map<string, string> }) {
  const base = `/comprasnet-disputa/v1/compras/${compra.chave}/itens/${item.numero}/lances`;
  const melhores = useCarga(true, () => lerLancesDoItem(`${base}/por-participante`, 2), `lances-melhores:${base}`);
  const todos = useCarga(true, () => lerLancesDoItem(base), `lances-todos:${base}`);
  const propostas = jaLido<PropostasDoItem>(chavePropostas(compra, item.numero));
  const minha = propostas?.minha ?? null;
  const meuValor = minha ? (minha.valorOfertado ?? minha.valor) : item.meuValor;
  // A lista de lances não diz de quem é cada lance; o seu é reconhecido pela empresa (quando vem) ou pelo seu valor.
  const eMeu = (l: LanceItem) => (l.cnpj ? l.cnpj === cnpj : meuValor != null && l.valor != null && Math.abs(l.valor - meuValor) < 0.00005);
  const ranking = (melhores.dados ?? []).filter((l) => !l.excluido && l.valor != null).sort((a, b) => (a.valor ?? 0) - (b.valor ?? 0));
  const lista = [...(todos.dados ?? [])].sort((a, b) => dataDe(b.dataHora) - dataDe(a.dataHora));
  const meus = lista.filter((l) => !l.excluido && eMeu(l)).length;
  return (
    <div className="painel-compras">
      <section className="cartao-secao-compras">
        <h4>
          <Gavel size={15} /> Melhor lance de cada participante
        </h4>
        <Estado carregando={melhores.carregando} erro={melhores.erro} recarregar={melhores.recarregar} forma="cartoes">
          {ranking.length === 0 ? (
            <p className="texto-fraco pequeno">O Compras.gov.br não mostra lances neste item (pode não ter tido disputa, ou ela ainda não começou).</p>
          ) : (
            <table className="tabela-lances-compras">
              <thead>
                <tr>
                  <th>Posição</th>
                  <th>Participante</th>
                  <th>Valor</th>
                </tr>
              </thead>
              <tbody>
                {ranking.map((l, i) => (
                  <tr key={i} className={eMeu(l) ? "meu" : ""}>
                    <td>{i + 1}º</td>
                    <td>{eMeu(l) ? "Você" : l.cnpj ? nomes.get(l.cnpj) || cnpjFormatadoAcomp(l.cnpj) : "Fornecedor"}</td>
                    <td>{moeda4(l.valor)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Estado>
      </section>
      <section className="cartao-secao-compras">
        <h4>
          <Gavel size={15} /> Todos os lances {lista.length ? `(${lista.length}${meus ? ` · ${meus} seus` : ""})` : ""}
        </h4>
        <Estado carregando={todos.carregando} erro={todos.erro} recarregar={todos.recarregar} forma="cartoes">
          {lista.length === 0 ? (
            <p className="texto-fraco pequeno">Nenhum lance registrado neste item.</p>
          ) : (
            <div className="rolagem-lances">
              <table className="tabela-lances-compras tabela-todos-lances">
                <thead>
                  <tr>
                    <th>Data/hora</th>
                    <th>Valor</th>
                    <th>Observação</th>
                  </tr>
                </thead>
                <tbody>
                  {lista.map((l, i) => (
                    <tr key={i} className={`${eMeu(l) ? "meu" : ""} ${l.excluido ? "excluido" : ""}`}>
                      <td>{dataHoraSeg(l.dataHora)}</td>
                      <td>{moeda4(l.valor)}</td>
                      <td>{[l.excluido && "Excluído pelo pregoeiro", eMeu(l) && "Seu lance", l.melhorDoParticipante && "Melhor do participante"].filter(Boolean).join(" · ")}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Estado>
      </section>
    </div>
  );
}

const dataHoraSeg = (s: string) => {
  const t = dataDe(s);
  return t ? new Date(t).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" }) : "—";
};

// ---------- Recursos ----------

function Recursos({ compra, item, cnpj, nomes }: { compra: CompraAcomp; item: ItemAcomp; cnpj: string; nomes: Map<string, string> }) {
  const caminho = `/v1/compras/${compra.chave}/itens/${item.numero}/fase-recursal/${item.sessao}`;
  const carga = useCarga(
    true,
    async () => {
      const d = await consultar(caminho).catch(async (e) => {
        if (!cnpj) throw e;
        return (await pedir({ caminho: `${FE}/v1/compras/${compra.chave}/itens/${item.numero}/fase-recursal-fornecedor/${item.sessao}`, captcha: false })).dados;
      });
      return lerFaseRecursal(d);
    },
    caminho,
  );
  const [ocupado, setOcupado] = useState(false);
  const fase: FaseRecursal | null = carga.dados ?? null;
  const v1 = `${FE}/v1/compras/${compra.chave}/itens/${item.numero}`;
  const minha = fase?.empresas.find((e) => e.cnpj === cnpj);
  const nome = (c: string, n: string) => (c === cnpj ? "Você" : n || nomes.get(c) || cnpjFormatadoAcomp(c));
  const prazoAberto = (rotulo: RegExp) => fase?.prazos.some((p) => rotulo.test(p.rotulo) && dataDe(p.dataHora) > Date.now()) ?? false;

  async function acao(texto: string, p: PedidoFornecedor) {
    if (!window.confirm(texto)) return;
    setOcupado(true);
    try {
      await pedir(p);
      avisar("Feito no Compras.gov.br.");
      carga.recarregar();
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    } finally {
      setOcupado(false);
    }
  }

  async function baixarArquivos(caminhoV2: string, rotulo: string) {
    try {
      const dados = await consultar(caminhoV2);
      const anexos = lerAnexos(Array.isArray(dados) ? dados : [dados]);
      if (!anexos.length) return avisar("Sem arquivos.", "erro");
      for (const a of anexos) salvarArquivo(await pedir(a.url ? { url: a.url } : { caminho: `${FE}${caminhoV2}`, captcha: true, baixar: true }), a.nome || rotulo);
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    }
  }

  return (
    <Estado carregando={carga.carregando} erro={carga.erro} recarregar={carga.recarregar}>
      {fase?.prazos.length ? (
        <div className="prazos-recurso">
          {fase.prazos.map((p) => (
            <span key={p.rotulo} className={dataDe(p.dataHora) > Date.now() ? "aberto" : ""}>
              <b>{p.rotulo}</b> até {dataHora(p.dataHora)}
            </span>
          ))}
        </div>
      ) : (
        <p className="texto-fraco pequeno">Este item ainda não tem fase recursal aberta.</p>
      )}
      <div className="linha-acoes">
        {prazoAberto(/julgamento/i) && (
          <button
            className="botao secundario pequeno"
            disabled={ocupado}
            onClick={() => acao(`Registrar intenção de recurso no JULGAMENTO DA PROPOSTA do item ${item.numero}?`, { metodo: "POST", caminho: `${v1}/intencoes-recurso`, corpo: { etapaSelecaoFornecedores: "JP" } })}
          >
            Intenção de recurso (julgamento)
          </button>
        )}
        {prazoAberto(/habilitação/i) && (
          <button
            className="botao secundario pequeno"
            disabled={ocupado}
            onClick={() => acao(`Registrar intenção de recurso na HABILITAÇÃO do item ${item.numero}?`, { metodo: "POST", caminho: `${v1}/intencoes-recurso`, corpo: { etapaSelecaoFornecedores: "HF" } })}
          >
            Intenção de recurso (habilitação)
          </button>
        )}
        {(minha?.intencao || minha?.etapa) && prazoAberto(/recurso$/i) && (
          <EnviarArquivo
            rotulo="Enviar recurso (arquivo)"
            confirmar={(n) => `Enviar "${n}" como RECURSO do item ${item.numero}? Depois, clique em "Concluir envio do recurso".`}
            enviar={async (arquivo) => {
              await pedir({ metodo: "POST", caminho: `${v1}/recursos`, arquivo });
              carga.recarregar();
            }}
          />
        )}
        {minha?.temRecurso && (
          <button className="botao acento pequeno" disabled={ocupado} onClick={() => acao(`Concluir o envio do recurso do item ${item.numero}? Depois disso não dá para mudar.`, { metodo: "PUT", caminho: `${v1}/recursos`, corpo: null })}>
            Concluir envio do recurso
          </button>
        )}
      </div>
      {fase && fase.empresas.length > 0 && (
        <ul className="recursos-compras">
          {fase.empresas.map((e) => (
            <li key={e.cnpj}>
              <strong>{nome(e.cnpj, e.empresa)}</strong>
              {e.intencao || e.etapa ? (
                <span>
                  Intenção de recurso{e.etapa ? ` (${e.etapa})` : ""} {e.dataIntencao && <span className="texto-fraco pequeno">{dataHora(e.dataIntencao)}</span>}
                  {e.intencao && <q>{e.intencao}</q>}
                </span>
              ) : null}
              {e.temRecurso && (
                <span>
                  Recurso: {e.situacaoRecurso || "enviado"} {e.dataRecurso && <span className="texto-fraco pequeno">{dataHora(e.dataRecurso)}</span>}{" "}
                  <button className="botao-link sem-margem" onClick={() => baixarArquivos(`/v2/compras/${compra.chave}/itens/${item.numero}/fase-recursal/${item.sessao}/recursos/${e.cnpj}/arquivos`, "recurso")}>
                    Baixar recurso
                  </button>
                </span>
              )}
              {e.contrarrazoes.map((c) => (
                <span key={c.cnpj} className="contrarrazao-compras">
                  Contrarrazão de {nome(c.cnpj, c.empresa)}: {c.situacao || "enviada"}{" "}
                  <button
                    className="botao-link sem-margem"
                    onClick={() => baixarArquivos(`/v2/compras/${compra.chave}/itens/${item.numero}/fase-recursal/${item.sessao}/recursos/${e.cnpj}/contrarrazoes/${c.cnpj}/arquivos`, "contrarrazao")}
                  >
                    Baixar
                  </button>
                </span>
              ))}
              {e.temRecurso && e.cnpj !== cnpj && prazoAberto(/contrarraz/i) && (
                <div className="linha-acoes">
                  <EnviarArquivo
                    rotulo="Enviar contrarrazão"
                    confirmar={(n) => `Enviar "${n}" como CONTRARRAZÃO ao recurso de ${nome(e.cnpj, e.empresa)}? Depois, clique em "Concluir contrarrazão".`}
                    enviar={async (arquivo) => {
                      await pedir({ metodo: "POST", caminho: `${v1}/recursos/${e.cnpj}/contrarrazoes`, arquivo });
                      carga.recarregar();
                    }}
                  />
                  {e.contrarrazoes.some((c) => c.cnpj === cnpj) && (
                    <button className="botao acento pequeno" disabled={ocupado} onClick={() => acao("Concluir o envio da contrarrazão? Depois disso não dá para mudar.", { metodo: "PUT", caminho: `${v1}/recursos/${e.cnpj}/contrarrazoes`, corpo: null })}>
                      Concluir contrarrazão
                    </button>
                  )}
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {(fase?.decisao || fase?.revisao) && (
        <div className="decisao-recurso">
          {[fase.decisao && { t: "Decisão do pregoeiro", d: fase.decisao }, fase.revisao && { t: "Decisão da autoridade", d: fase.revisao }]
            .filter((x): x is { t: string; d: NonNullable<FaseRecursal["decisao"]> } => !!x)
            .map(({ t, d }) => (
              <div key={t}>
                <strong>
                  {t}: {d.situacao}
                </strong>
                <span className="texto-fraco pequeno">{[d.responsavel, dataHora(d.dataHora)].filter(Boolean).join(" · ")}</span>
                {d.fundamentacao && <p>{d.fundamentacao}</p>}
              </div>
            ))}
          <button className="botao-link sem-margem" onClick={() => baixarArquivos(`/v2/compras/${compra.chave}/itens/${item.numero}/fase-recursal/${item.sessao}/arquivos`, "decisao")}>
            Baixar arquivos da decisão
          </button>
        </div>
      )}
    </Estado>
  );
}

