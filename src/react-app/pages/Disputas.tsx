import { Check, ChevronDown, CircleX, ClipboardCopy, Download, FileText, Gauge, Info, Layers, ListOrdered, Play, RefreshCw, Square, TriangleAlert, Volume2, VolumeX, Zap } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { podeEditar, podeVer } from "../../shared/permissoes";
import { type CompraDisputa, type ConfigItemRobo, FAIXA_FECHADA, FASES, ITEM_ROBO_PADRAO, type ItemDisputa, lerCompra, lerItemDisputa, type SubitemDisputa, NOMES_MODO, normalizarModo, precisaQuatroCasas, SEGUNDOS_FINAIS } from "../../shared/robo";
import type { Usuario } from "../../shared/tipos";
import { api, mensagemDeErro } from "../api";
import { avisar, Modal, Vazio } from "../components/Ui";
import { EsqueletoCartoes, EsqueletoLinhas } from "../components/Esqueleto";
import { paraNumero } from "../formato";
import { link } from "../rota";
import { AvisoAtalhoSite } from "../components/AvisoAtalhoSite";
import { AvisoAberturaFalhou } from "../components/DiagnosticoAbertura";
import { lerDiagnosticoDoApp } from "../diagnosticoMac";
import { noAplicativo, noAtalhoDoSite, type PainelRobo, ponte, type RelatorioDisputa, type ResultadoTesteRobo, temPonte } from "../robo/ponte";
import { BotaoRecarregarGovBr } from "../robo/ErroCompras";
import { SemContaGovBr } from "../robo/ConexaoGovBr";
import { gruposDaCompra } from "./licitacoes/comprasCadastro";

// Página Disputas: o robô roda dentro do aplicativo (recebe os lances em tempo real e responde na hora).
// Aqui só mostramos o que ele vê, guardamos a configuração de cada item e registramos os lances.

const EM_DISPUTA = new Set(["LA", "AL", "LF", "DM", "DF"]);
const ENCERRADAS = new Set(["E", "FE", "JE", "HE", "AE", "AR", "AC", "PE", "PR", "JR", "D1", "D2", "JT", "B3"]);
const abaDoItem = (fase: string) => (EM_DISPUTA.has(fase) ? "disputa" : ENCERRADAS.has(fase) ? "encerrados" : "aguardando");

const moeda = (v: number | null, quatro: boolean) =>
  v == null ? "—" : v.toLocaleString("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: quatro ? 4 : 2, maximumFractionDigits: quatro ? 4 : 2 });

const relogio = (seg: number) => {
  const s = Math.max(0, Math.floor(seg));
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(Math.floor(s / 3600))}:${p(Math.floor((s % 3600) / 60))}:${p(s % 60)}`;
};

const textoNumero = (v: number | null | undefined) => (v == null ? "" : String(v).replace(".", ","));

interface CompraNaTela {
  compra: CompraDisputa;
  itens: ItemDisputa[];
  lida: boolean;
  emDisputa: boolean;
  erro: string;
}

export function Disputas({ usuario }: { usuario: Usuario }) {
  const pode = podeVer(usuario.permissoes, "orcamento") && podeEditar(usuario.permissoes, "licitacoes");
  const [ligada, setLigada] = useState(temPonte());
  const [antigo, setAntigo] = useState(false); // aplicativo sem o motor novo
  const [painel, setPainel] = useState<PainelRobo | null>(null);
  const [lidoEm, setLidoEm] = useState(Date.now());
  const [agora, setAgora] = useState(Date.now());
  const [aba, setAba] = useState<"pregao" | "dispensa">("dispensa");
  const [abertas, setAbertas] = useState<Set<string>>(new Set());
  const [abaItens, setAbaItens] = useState<Record<string, string>>({});
  const [config, setConfig] = useState<Record<string, ConfigItemRobo>>({});
  const [textos, setTextos] = useState<Record<string, string>>({});
  const [entrandoDesde, setEntrandoDesde] = useState<number | null>(null);
  const [classificacao, setClassificacao] = useState<{ compra: string; item: number; titulo: string } | null>(null);
  const mexidas = useRef(new Set<string>());
  const configCarregada = useRef(new Set<string>());
  const lancesEnviados = useRef(new Set<number>());
  const configRef = useRef(config);
  configRef.current = config;
  const painelRef = useRef<PainelRobo | null>(null);
  const [som, setSom] = useState(() => {
    try {
      return localStorage.getItem("disputas-som") !== "0";
    } catch {
      return true;
    }
  });
  // Itens em que alguém acabou de dar lance (o melhor lance mudou): treme por um instante.
  const [tremendo, setTremendo] = useState<Map<string, number>>(new Map());
  const melhoresAntes = useRef(new Map<string, number>());
  const avisosDados = useRef(new Set<string>());
  // Resultado das disputas que acabaram: junta por alguns segundos (várias dispensas acabam às 14h) e mostra.
  const [resultadosNaTela, setResultadosNaTela] = useState<NonNullable<PainelRobo["resultados"]> | null>(null);
  const vistos = useRef<Set<string>>(
    (() => {
      try {
        return new Set<string>(JSON.parse(localStorage.getItem("disputas-resultados-vistos") || "[]"));
      } catch {
        return new Set<string>();
      }
    })(),
  );
  const juntando = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [fechada, setFechada] = useState<Record<string, string>>({});
  const [enviandoFechada, setEnviandoFechada] = useState<string | null>(null);
  const [testeRobo, setTesteRobo] = useState(false);
  const [verRelatorios, setVerRelatorios] = useState(false);

  // A ponte pode aparecer um pouco depois da página carregar.
  useEffect(() => {
    if (ligada) return;
    const t = setInterval(() => temPonte() && setLigada(true), 1000);
    return () => clearInterval(t);
  }, [ligada]);

  // Painel do robô: pergunta ao aplicativo (no próprio computador, sem ir ao Compras.gov.br) várias vezes por segundo.
  useEffect(() => {
    if (!ligada) return;
    let vivo = true;
    let erros = 0;
    const ler = async () => {
      try {
        const p = await ponte.painel();
        if (!vivo) return;
        erros = 0;
        setPainel(p);
        painelRef.current = p;
        setLidoEm(Date.now());
      } catch (e) {
        if (/Pedido desconhecido|desconhecido/i.test(mensagemDeErro(e))) setAntigo(true);
        if (++erros > 3 && vivo) setPainel(null);
      }
    };
    ler();
    const t = setInterval(ler, 300);
    const r = setInterval(() => setAgora(Date.now()), 250);
    return () => {
      vivo = false;
      clearInterval(t);
      clearInterval(r);
    };
  }, [ligada]);

  const compras: CompraNaTela[] = useMemo(
    () =>
      (painel?.compras ?? [])
        .map((c) => {
          const compra = lerCompra({ chaveCompra: c.chave, ...c.info });
          return compra ? { compra, itens: c.itens.map(lerItemDisputa).filter((i) => i.numero !== 0), lida: c.lida, emDisputa: c.emDisputa, erro: c.erro } : null;
        })
        .filter((x): x is CompraNaTela => !!x),
    [painel],
  );

  // Alguém deu lance: o melhor lance do item mudou e não é o nosso → treme o item.
  useEffect(() => {
    const novos: string[] = [];
    for (const c of compras)
      for (const i of c.itens) {
        const k = `${c.compra.chave}:${i.numero}`;
        if (i.melhorLance == null) continue;
        const antes = melhoresAntes.current.get(k);
        melhoresAntes.current.set(k, i.melhorLance);
        const nosso = i.nossoLance != null && i.melhorLance >= i.nossoLance - 1e-9;
        if (antes != null && Math.abs(antes - i.melhorLance) > 1e-9 && !nosso) novos.push(k);
      }
    if (!novos.length) return;
    const marca = Date.now();
    setTremendo((t) => new Map([...t, ...novos.map((k) => [k, marca] as [string, number])]));
    if (som) tocar("lance");
    setTimeout(() => setTremendo((t) => new Map([...t].filter(([, m]) => m !== marca))), 700);
  }, [compras]); // eslint-disable-line react-hooks/exhaustive-deps

  // Avisos sonoros do cronômetro: faltando 2 min, 1 min, 30 s e 10 s (cada um uma vez por item).
  useEffect(() => {
    if (!som) return;
    const atrasoSeg = (agora - lidoEm) / 1000;
    for (const c of compras)
      for (const i of c.itens) {
        if (i.restanteSeg == null || !EM_DISPUTA.has(i.fase)) continue;
        const r = i.restanteSeg - atrasoSeg;
        const k = `${c.compra.chave}:${i.numero}`;
        for (const limite of [120, 60, 30, 10]) {
          const chave = `${k}:${limite}`;
          if (r <= limite && r > limite - 4 && !avisosDados.current.has(chave)) {
            avisosDados.current.add(chave);
            tocar(limite <= 10 ? "final" : limite <= 30 ? "urgente" : "aviso");
          }
          if (r > limite + 5) avisosDados.current.delete(chave); // cronômetro reiniciou (prorrogação)
        }
      }
  }, [agora]); // eslint-disable-line react-hooks/exhaustive-deps

  // Disputas encerradas: abre a janela com a posição em cada item.
  useEffect(() => {
    const novos = (painel?.resultados ?? []).filter((r) => !vistos.current.has(`${r.compra}:${r.item}:${r.em}`));
    if (!novos.length || juntando.current) return;
    juntando.current = setTimeout(() => {
      juntando.current = null;
      const todos = (painelRef.current?.resultados ?? []).filter((r) => !vistos.current.has(`${r.compra}:${r.item}:${r.em}`));
      if (!todos.length) return;
      todos.forEach((r) => vistos.current.add(`${r.compra}:${r.item}:${r.em}`));
      try {
        localStorage.setItem("disputas-resultados-vistos", JSON.stringify([...vistos.current].slice(-300)));
      } catch {
        /* sem armazenamento */
      }
      setResultadosNaTela((atual) => [...(atual ?? []), ...todos]);
      if (som) tocar("aviso");
    }, 4000);
  }, [painel?.resultados]); // eslint-disable-line react-hooks/exhaustive-deps

  // Pregões podem durar horas: se a ligação com o Compras.gov.br cair com robô ligado, avisa na hora (e toca).
  const roboLigado = Object.values(config).some((c) => c.ligado);
  const conexaoRuim =
    roboLigado && ligada && (!painel || agora - lidoEm > 4000 || (painel.fase !== "pronto" && painel.fase !== "erro-lista") || painel.conectado === false);
  const ultimoAlarme = useRef(0);
  useEffect(() => {
    if (!conexaoRuim || !som || Date.now() - ultimoAlarme.current < 15000) return;
    ultimoAlarme.current = Date.now();
    tocar("urgente");
  }, [conexaoRuim, agora]); // eslint-disable-line react-hooks/exhaustive-deps

  async function enviarFechada(k: string, compra: string, item: ItemDisputa, quatro: boolean) {
    const valor = paraNumero(fechada[k] ?? "");
    if (!(valor && valor > 0)) return avisar("Informe o valor do lance fechado.", "erro");
    if (item.nossoLance != null && valor >= item.nossoLance) return avisar("O lance fechado precisa ser menor que o seu lance atual.", "erro");
    if (!window.confirm(`Enviar o lance ÚNICO da etapa fechada no item ${item.numero}?\n\n${moeda(valor, quatro)}\n\nDepois de enviado, não dá para mudar.`)) return;
    setEnviandoFechada(k);
    try {
      const r = await ponte.lance(compra, item.numero, valor, item.fase);
      if (!r.ok) throw new Error(r.mensagem || `O Compras.gov.br recusou (${r.status}).`);
      avisar(`Lance fechado de ${moeda(valor, quatro)} enviado.`);
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    } finally {
      setEnviandoFechada(null);
    }
  }

  // Configuração dos itens: vem da plataforma (vale para a equipe) e vai para o robô do aplicativo.
  const chavesCompras = compras.map((c) => c.compra.chave).join(",");
  useEffect(() => {
    const faltam = chavesCompras.split(",").filter((k) => k && !configCarregada.current.has(k));
    if (!faltam.length) return;
    faltam.forEach((k) => configCarregada.current.add(k));
    api<{ itens: Record<string, ConfigItemRobo> }>(`/robo/itens?compras=${encodeURIComponent(faltam.join(","))}`)
      .then((r) => {
        setConfig((atual) => {
          const novo = { ...r.itens, ...atual };
          ponte.configurar(novo).catch(() => {});
          return novo;
        });
        setTextos((t) => {
          const novo = { ...t };
          for (const [k, c] of Object.entries(r.itens)) {
            novo[`${k}:minimo`] ??= textoNumero(c.minimo);
            // O desconto não é copiado para o campo: ele mostra o salvo ou, sem ele, o intervalo mínimo do edital.
          }
          return novo;
        });
      })
      .catch((e) => {
        faltam.forEach((k) => configCarregada.current.delete(k));
        avisar(mensagemDeErro(e), "erro");
      });
  }, [chavesCompras]);

  // Modo de disputa de cada pregão (aberto, aberto e fechado…): pelos dados abertos do Compras.gov.br (não muda, fica
  // guardado no navegador). Vai junto com a configuração para o robô do aplicativo.
  const [modos, setModos] = useState<Record<string, string>>(() => {
    try {
      return JSON.parse(localStorage.getItem("montzion:modos-disputa") ?? "{}") as Record<string, string>;
    } catch {
      return {};
    }
  });
  const modosPedidos = useRef(new Set<string>());
  const chavesPregao = compras.filter((c) => c.compra.modalidade !== "dispensa").map((c) => c.compra.chave).join(",");
  useEffect(() => {
    const faltam = chavesPregao.split(",").filter((k) => /^\d{17}$/.test(k) && !modos[k] && !modosPedidos.current.has(k));
    faltam.forEach((k) => modosPedidos.current.add(k));
    for (const k of faltam) {
      api<{ resultado?: { modoDisputaNomePncp?: string }[] }>(`/mercado/compra?chave=${k}`)
        .then((r) => {
          const modo = normalizarModo(r.resultado?.[0]?.modoDisputaNomePncp);
          if (modo) setModos((m) => ({ ...m, [k]: modo }));
        })
        .catch(() => modosPedidos.current.delete(k));
    }
  }, [chavesPregao]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    try {
      localStorage.setItem("montzion:modos-disputa", JSON.stringify(modos));
    } catch {
      /* sem armazenamento: lê de novo na próxima vez */
    }
    ponte.definirModos(modos);
    if (Object.keys(configRef.current).length) ponte.configurar(configRef.current).catch(() => {});
  }, [modos]);
  /** Modo da compra: dados abertos, o que veio da lista ou, sem isso, um item já no aleatório/etapa fechada. */
  const modoDa = (c: CompraNaTela) =>
    modos[c.compra.chave] || normalizarModo(c.compra.modoDisputa) || (c.itens.some((i) => ["AL", "AF", "LF"].includes(i.fase)) ? "aberto-fechado" : "");

  // Lances que o robô deu: registra na plataforma e avisa o aplicativo que já registrou.
  useEffect(() => {
    const novos = (painel?.lances ?? []).filter((l) => !lancesEnviados.current.has(l.id));
    if (!novos.length) return;
    novos.forEach((l) => lancesEnviados.current.add(l.id));
    Promise.all(
      novos.map((l) => api("/robo/lances", { corpo: { compra: l.compra, item: l.item, valor: l.valor, ok: l.ok, mensagem: l.mensagem ?? "" } }).catch(() => {})),
    ).then(() => ponte.confirmar(novos.map((l) => l.id)).catch(() => {}));
  }, [painel?.lances]);

  // Como no Siga Pregão: compra com disputa acontecendo já aparece aberta.
  useEffect(() => {
    const abrir = compras.filter((c) => c.itens.some((i) => abaDoItem(i.fase) !== "encerrados") && !mexidas.current.has(c.compra.chave)).map((c) => c.compra.chave);
    if (abrir.some((k) => !abertas.has(k))) setAbertas((s) => new Set([...s, ...abrir]));
  }, [compras, abertas]);

  // Abre na aba (pregões ou dispensas) onde há disputa.
  const temDispensa = compras.some((c) => c.compra.modalidade === "dispensa");
  const temPregao = compras.some((c) => c.compra.modalidade !== "dispensa");
  useEffect(() => {
    if (aba === "dispensa" && !temDispensa && temPregao) setAba("pregao");
    if (aba === "pregao" && !temPregao && temDispensa) setAba("dispensa");
  }, [temDispensa, temPregao]); // eslint-disable-line react-hooks/exhaustive-deps

  // Salva a configuração de um item: no robô do aplicativo na hora, na plataforma um instante depois.
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  function mudarItem(k: string, novo: Partial<ConfigItemRobo>) {
    mudarVarios({ [k]: novo });
  }

  /** Vários itens de uma vez (ex.: o grupo e os itens dele): UM envio ao aplicativo, para não chegar fora de ordem. */
  function mudarVarios(mudancas: Record<string, Partial<ConfigItemRobo>>) {
    const todos = { ...configRef.current };
    for (const [k, novo] of Object.entries(mudancas)) todos[k] = { ...(todos[k] ?? ITEM_ROBO_PADRAO), ...novo };
    configRef.current = todos;
    setConfig(todos);
    ponte.configurar(todos).catch((e) => avisar(mensagemDeErro(e), "erro"));
    for (const k of Object.keys(mudancas)) {
      const item = todos[k];
      clearTimeout(timers.current.get(k));
      timers.current.set(
        k,
        setTimeout(() => api(`/robo/itens/${encodeURIComponent(k)}`, { metodo: "PUT", corpo: { item } }).catch((e) => avisar(mensagemDeErro(e), "erro")), 500),
      );
    }
  }

  // Desconto do item: em R$ ou em %, como o intervalo mínimo entre lances do edital. Sem nada digitado, o campo já
  // vem com o intervalo do edital (ex.: R$ 0,01 ou 0,5%); a pessoa pode aumentar.
  function descontoDoItem(k: string, i: ItemDisputa, cfg: ConfigItemRobo) {
    const temEdital = i.variacaoMinima != null && i.variacaoMinima > 0;
    // Robô ligado com um desconto salvo de outro tipo (ligado numa versão antiga): mostra o que o robô está usando.
    if (cfg.ligado && cfg.desconto > 0 && temEdital && (cfg.tipoDesconto ?? "P") !== (i.tipoVariacao === "P" ? "P" : "V")) {
      const t = cfg.tipoDesconto ?? "P";
      return { tipo: t, texto: textoNumero(cfg.desconto), valor: cfg.desconto, temEdital };
    }
    const tipo: "P" | "V" = temEdital ? (i.tipoVariacao === "P" ? "P" : "V") : (cfg.tipoDesconto ?? "P");
    const salvo = (cfg.tipoDesconto ?? "P") === tipo && cfg.desconto > 0 ? cfg.desconto : null;
    const padrao = salvo ?? (temEdital ? (i.variacaoMinima as number) : 0);
    const digitado = textos[`${k}:desconto`];
    return { tipo, texto: digitado ?? (padrao ? textoNumero(padrao) : ""), valor: digitado != null ? (paraNumero(digitado) ?? 0) : padrao, temEdital };
  }

  function descontoInvalido(tipo: "P" | "V", n: number, item: ItemDisputa) {
    if (!(n >= 0)) return "O desconto não pode ser negativo.";
    if (tipo === "P" && n > 50) return "O desconto precisa ficar entre 0 e 50%.";
    if (tipo === "V" && item.nossoLance != null && n >= item.nossoLance) return "O desconto em R$ precisa ser menor que o seu lance atual.";
    return "";
  }

  // Como no Siga Pregão: o mínimo e o desconto só mudam com o robô PARADO. Ao ligar, vale o que está digitado.
  // (Antes o robô usava o valor a cada tecla: digitando 290, no "2" ele já entendia mínimo 2 e dava lance.)
  function alternarRobo(k: string, item: ItemDisputa) {
    const cfg = config[k] ?? ITEM_ROBO_PADRAO;
    if (cfg.ligado) return mudarItem(k, { ligado: false });
    const digitado = (textos[`${k}:minimo`] ?? "").trim();
    const minimo = paraNumero(digitado) ?? (digitado ? null : cfg.minimo);
    const { tipo: tipoDesconto, valor: desconto } = descontoDoItem(k, item, cfg);
    if (digitado && minimo == null) return avisar(`Não entendi o lance mínimo "${digitado}". Digite só o número, por exemplo 1529,80.`, "erro");
    if (!(minimo && minimo > 0)) return avisar("Informe o lance mínimo antes de ligar o robô.", "erro");
    const invalido = descontoInvalido(tipoDesconto, desconto, item);
    if (invalido) return avisar(invalido, "erro");
    if (item.nossoLance != null && minimo > item.nossoLance) avisar("O lance mínimo está acima do seu lance atual: o robô não vai baixar.", "erro");
    const ref = item.nossoLance ?? item.melhorLance;
    if (ref != null && minimo < ref * 0.6 && !window.confirm(`Confirma o lance mínimo de ${moeda(minimo, cfg.quatroCasas)}?\n\nEle está ${Math.round((1 - minimo / ref) * 100)}% abaixo de ${moeda(ref, cfg.quatroCasas)}.`)) return;
    mudarItem(k, { minimo, desconto, tipoDesconto, ligado: true });
  }

  // Novo mínimo com o robô LIGADO: só vale ao confirmar (Enter ou "Aplicar"). Enquanto digita, o robô continua com o
  // mínimo anterior (o problema antigo: digitando 290, no "2" o robô já entendia mínimo 2). O robô não para.
  function aplicarMinimo(k: string, item: ItemDisputa) {
    const cfg = configRef.current[k] ?? ITEM_ROBO_PADRAO;
    const texto = textos[`${k}:minimo`];
    if (texto == null) return;
    const minimo = paraNumero(texto);
    if (!(minimo && minimo > 0)) return avisar("Informe um lance mínimo válido.", "erro");
    if (cfg.minimo != null && Math.abs(minimo - cfg.minimo) < 1e-9) return;
    const q = cfg.quatroCasas || precisaQuatroCasas(item);
    if (item.nossoLance != null && minimo > item.nossoLance) avisar("O novo mínimo está acima do seu lance atual: o robô não vai baixar.", "erro");
    const ref = item.nossoLance ?? item.melhorLance;
    if (ref != null && minimo < ref * 0.6 && !window.confirm(`Confirma o novo lance mínimo de ${moeda(minimo, q)}?\n\nEle está ${Math.round((1 - minimo / ref) * 100)}% abaixo de ${moeda(ref, q)}.`)) return;
    mudarItem(k, { minimo });
    avisar(`Novo mínimo de ${moeda(minimo, q)} aplicado. O robô continuou ligado.`);
  }

  // Quanto tempo está em "Entrando na sala de disputa" (depois de 20 s aparecem as ajudas).
  const faseAtual = painel?.fase ?? "sem-login";
  useEffect(() => {
    if (faseAtual !== "entrando") return setEntrandoDesde(null);
    setEntrandoDesde((d) => d ?? Date.now());
  }, [faseAtual]);

  async function copiarDiagnostico() {
    try {
      const { texto } = await ponte.diagnostico();
      await navigator.clipboard.writeText(texto);
      avisar("Diagnóstico copiado. Cole na conversa com o suporte (não tem senhas, chaves nem CPF).");
    } catch (e) {
      const msg = mensagemDeErro(e);
      avisar(/desconhecido/i.test(msg) ? "Atualize o aplicativo para copiar o diagnóstico." : msg, "erro");
    }
  }

  async function entrar(mostrar = false) {
    try {
      await ponte.entrar(mostrar);
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    }
  }

  const visiveis = compras.filter((c) => (aba === "pregao" ? c.compra.modalidade !== "dispensa" : c.compra.modalidade === "dispensa"));
  // Em cima: compras com disputa acontecendo (ou ainda sendo verificadas). Embaixo, recolhidas: sem disputa agora.
  const ativas = visiveis.filter((c) => c.lida && c.emDisputa);
  const semDisputa = visiveis.filter((c) => c.lida && !c.emDisputa);
  const conferindo = visiveis.filter((c) => !c.lida).length;
  const ultimoLance = painel?.ultimoLance ?? null;

  // ---------- Grupo: lance em cada item; o valor do grupo é a soma de unitário × quantidade ----------

  /** O item do grupo no formato de item (para o desconto e o intervalo do edital). */
  const comoItem = (g: ItemDisputa, s: SubitemDisputa): ItemDisputa => ({
    ...g,
    numero: s.numero,
    descricao: s.descricao,
    nossoLance: s.nosso,
    melhorLance: s.melhor,
    variacaoMinima: s.variacaoMinima ?? g.variacaoMinima,
    tipoVariacao: s.tipoVariacao ?? g.tipoVariacao,
    subitens: [],
  });

  function minimoDoSubitem(sk: string) {
    return paraNumero(textos[`${sk}:minimo`] ?? "") ?? (configRef.current[sk] ?? ITEM_ROBO_PADRAO).minimo;
  }

  function alternarRoboGrupo(chave: string, g: ItemDisputa) {
    const k = `${chave}:${g.numero}`;
    const cfg = configRef.current[k] ?? ITEM_ROBO_PADRAO;
    if (cfg.ligado) return mudarItem(k, { ligado: false });
    let total = 0;
    const acima: number[] = [];
    const mudancas: Record<string, Partial<ConfigItemRobo>> = {};
    for (const s of g.subitens) {
      const sk = `${chave}:${s.numero}`;
      const minimo = minimoDoSubitem(sk);
      if (!(minimo && minimo > 0)) return avisar(`Informe o lance mínimo do item ${s.numero} do grupo antes de ligar o robô.`, "erro");
      const item = comoItem(g, s);
      const scfg = configRef.current[sk] ?? ITEM_ROBO_PADRAO;
      const { tipo, valor } = descontoDoItem(sk, item, scfg);
      const invalido = descontoInvalido(tipo, valor, item);
      if (invalido) return avisar(`Item ${s.numero}: ${invalido}`, "erro");
      if (s.nosso != null && minimo > s.nosso) acima.push(s.numero);
      total += minimo * s.quantidade;
      mudancas[sk] = { minimo, desconto: valor, tipoDesconto: tipo };
    }
    if (acima.length) avisar(`O mínimo dos itens ${acima.join(", ")} está acima do seu lance atual: o robô não baixa esses itens.`, "erro");
    mudancas[k] = { minimo: Math.round(total * 100) / 100, ligado: true };
    mudarVarios(mudancas);
  }

  const grupoDisputa = (c: CompraDisputa, g: ItemDisputa, modo: string, atraso: number) => {
    const k = `${c.chave}:${g.numero}`;
    const cfg = config[k] ?? ITEM_ROBO_PADRAO;
    const restante = g.restanteSeg == null ? null : g.restanteSeg - atraso;
    const nossoTotal = g.subitens.every((s) => s.nosso != null) ? Math.round(g.subitens.reduce((t, s) => t + (s.nosso ?? 0) * s.quantidade, 0) * 100) / 100 : null;
    const minimos = g.subitens.map((s) => minimoDoSubitem(`${c.chave}:${s.numero}`));
    const minimoTotal = minimos.every((m) => m != null && m > 0) ? g.subitens.reduce((t, s, n) => t + (minimos[n] as number) * s.quantidade, 0) : null;
    // O total que o Compras.gov.br mostra para o grupo precisa bater com a soma dos itens.
    const naoBate = nossoTotal != null && g.nossoLance != null && Math.abs(g.nossoLance - nossoTotal) > Math.max(0.05, nossoTotal * 0.002);
    const melhor = g.melhorLance;
    const nosso = nossoTotal != null && melhor != null && !naoBate && melhor >= nossoTotal - 1e-9;
    const naFaixa = modo === "aberto-fechado" && !cfg.lutarPrimeiro && !nosso && melhor != null && nossoTotal != null && nossoTotal <= melhor * (1 + FAIXA_FECHADA / 100) + 1e-9;
    const situacao = naoBate ? "" : naFaixa ? "faixa" : g.situacao === "G" || nosso ? "ganhando" : g.situacao === "E" ? "empatado" : melhor != null ? "perdendo" : "";
    const msg = painel?.mensagens[k];
    return (
      <div key={k} className={`item-disputa grupo-disputa ${situacao} ${cfg.ligado ? "robo-ligado" : ""} ${faixaTempo(g.fase, restante)} ${tremendo.has(k) ? "lance-novo" : ""}`}>
        <div className="item-disputa-titulo">
          <strong className="titulo-grupo-disputa">
            <Layers size={16} /> GRUPO {Math.abs(g.numero)} | {g.subitens.length} itens
          </strong>
          {situacao && <span className={`selo-situacao ${situacao}`}>{naFaixa ? "NA FAIXA DA FECHADA" : situacao.toUpperCase()}</span>}
          {naoBate && <span className="selo-situacao conferir">CONFERIR VALORES</span>}
          {g.colocacao && (
            <span className="selo-colocacao" title="Pela última classificação lida">
              {g.colocacao.posicao}º de {g.colocacao.total}
            </span>
          )}
          <button className="botao secundario pequeno botao-classificacao" onClick={() => setClassificacao({ compra: c.chave, item: g.numero, titulo: `Grupo ${Math.abs(g.numero)}` })}>
            <ListOrdered size={14} /> Classificação
          </button>
        </div>

        <div className="tabela-grupo-disputa" role="table" aria-label={`Itens do grupo ${Math.abs(g.numero)}`}>
          <div className="linha-grupo-disputa cabeca" role="row">
            <span>Item</span>
            <span>Qtde</span>
            <span>Melhor (un.)</span>
            <span>Meu lance (un.)</span>
            <span>Total do item</span>
            <span>Lance mínimo (un.)</span>
            <span>Desconto</span>
          </div>
          {g.subitens.map((s) => {
            const sk = `${c.chave}:${s.numero}`;
            const scfg = config[sk] ?? ITEM_ROBO_PADRAO;
            const item = comoItem(g, s);
            const desc = descontoDoItem(sk, item, scfg);
            const meuMelhor = s.nosso != null && s.melhor != null && s.melhor >= s.nosso - 1e-9;
            return (
              <div key={sk} className="linha-grupo-disputa" role="row">
                <span className="descricao-subitem">
                  <b>{s.numero}</b> {s.descricao || `Item ${s.numero}`}
                </span>
                <span data-rotulo="Qtde">{s.quantidade.toLocaleString("pt-BR")}</span>
                <span data-rotulo="Melhor (un.)" className={s.melhor == null ? "texto-fraco" : meuMelhor ? "texto-verde" : "texto-perigo"}>
                  {s.melhor == null ? "—" : moeda(s.melhor, false)}
                </span>
                <span data-rotulo="Meu lance (un.)">
                  <strong>{moeda(s.nosso, false)}</strong>
                </span>
                <span data-rotulo="Total do item">{s.nosso == null ? "—" : moeda(s.nosso * s.quantidade, false)}</span>
                <span data-rotulo="Lance mínimo (un.)" className="entrada">
                  <input
                    inputMode="decimal"
                    value={textos[`${sk}:minimo`] ?? textoNumero(scfg.minimo)}
                    onChange={(e) => setTextos((t) => ({ ...t, [`${sk}:minimo`]: e.target.value }))}
                    onBlur={(e) => !cfg.ligado && mudarItem(sk, { minimo: paraNumero(e.target.value) })}
                    disabled={cfg.ligado}
                    title={cfg.ligado ? "Pare o robô do grupo para alterar" : "Valor unitário mínimo deste item"}
                    aria-label={`Lance mínimo do item ${s.numero} do grupo`}
                  />
                </span>
                <span data-rotulo={`Desconto (${desc.tipo === "V" ? "R$" : "%"})`} className="entrada">
                  <input
                    inputMode="decimal"
                    value={desc.texto}
                    onChange={(e) => setTextos((t) => ({ ...t, [`${sk}:desconto`]: e.target.value }))}
                    onBlur={(e) => {
                      const n = paraNumero(e.target.value) ?? 0;
                      if (!cfg.ligado && !descontoInvalido(desc.tipo, n, item)) mudarItem(sk, { desconto: n, tipoDesconto: desc.tipo });
                    }}
                    disabled={cfg.ligado}
                    placeholder={desc.tipo === "V" ? "0,00" : "0"}
                    title={desc.temEdital ? "Quanto baixar neste item a cada lance (no mínimo o intervalo do edital)" : "0 = o menor valor permitido"}
                    aria-label={`Desconto do item ${s.numero} do grupo (${desc.tipo === "V" ? "em reais" : "em porcentagem"})`}
                  />
                </span>
              </div>
            );
          })}
        </div>

        <div className="resumo-grupo-disputa">
          <div className={`valor-disputa melhor-lance ${tremendo.has(k) ? "tremer" : ""}`} key={tremendo.has(k) ? `t${tremendo.get(k)}` : "parado"}>
            <span>Melhor lance do grupo</span>
            <strong className={naoBate ? "" : nosso ? "texto-verde" : "texto-perigo"}>
              {moeda(melhor, false)} {!naoBate && melhor != null && <em className={`selo-quem ${nosso ? "voce" : ""}`}>{nosso ? "VOCÊ" : "CONCORRENTE"}</em>}
            </strong>
          </div>
          <div className="valor-disputa">
            <span>Meu total (soma dos itens)</span>
            <strong className={naoBate ? "" : nosso ? "texto-verde" : "texto-perigo"}>{moeda(nossoTotal, false)}</strong>
            {melhor != null && nossoTotal != null && !nosso && !naoBate && <small className="texto-fraco">{(((nossoTotal / melhor) - 1) * 100).toFixed(1).replace(".", ",")}% acima do 1º</small>}
          </div>
          <div className="valor-disputa">
            <span>Mínimo do grupo</span>
            <strong>{minimoTotal == null ? "—" : moeda(minimoTotal, false)}</strong>
            {minimoTotal != null && melhor != null && <small className={minimoTotal < melhor ? "texto-verde" : "texto-perigo"}>{minimoTotal < melhor ? "dá para passar o 1º" : "não passa o 1º"}</small>}
          </div>
          <div className={`cronometro-disputa ${faixaTempo(g.fase, restante)}`} title="Tempo que falta para a etapa terminar">
            <span>{g.fase === "AL" ? "aleatório" : restante != null ? relogio(restante) : "—"}</span>
          </div>
          <button
            className={`botao-robo ${cfg.ligado ? "ligado" : ""}`}
            onClick={() => alternarRoboGrupo(c.chave, g)}
            aria-label={cfg.ligado ? `Parar o robô no grupo ${Math.abs(g.numero)}` : `Ligar o robô no grupo ${Math.abs(g.numero)}`}
            title={cfg.ligado ? "Parar o robô" : "Ligar o robô no grupo (dá lance em cada item, até o mínimo de cada um)"}
          >
            {cfg.ligado ? <Square /> : <Play />}
          </button>
        </div>
        {naoBate && (
          <p className="alerta pequeno">
            O Compras.gov.br mostra {moeda(g.nossoLance, false)} para o seu lance no grupo, mas a soma dos itens dá {moeda(nossoTotal, false)}. Enquanto não bater, o robô não dá lance neste grupo.
          </p>
        )}
        <div className="item-disputa-opcoes">
          {modo === "aberto-fechado" && (
            <label className="opcao-lutar-primeiro" title={`Desmarcado (padrão), o robô deixa o total do grupo até ${FAIXA_FECHADA}% acima do 1º para ir à etapa fechada sem mostrar o seu preço. Marcado, disputa o 1º lugar.`}>
              <input type="checkbox" checked={!!cfg.lutarPrimeiro} onChange={(e) => mudarItem(k, { lutarPrimeiro: e.target.checked })} /> Lutar pelo 1º lugar
            </label>
          )}
          <label>
            <input type="checkbox" checked={cfg.naoAguardar} onChange={(e) => mudarItem(k, { naoAguardar: e.target.checked })} /> Não esperar os últimos {SEGUNDOS_FINAIS} segundos para cobrir
          </label>
        </div>
        <p className="texto-fraco pequeno nota-grupo-disputa">
          {FASES[g.fase] ?? g.fase} · o robô decide pelo total do grupo e dá lance em cada item, começando pelo que tem mais folga até o mínimo dele.
        </p>
        <p className={`mensagem-robo ${msg?.erro ? "erro" : ""}`}>{cfg.ligado ? (msg?.texto ?? "Robô ligado") : "Robô parado"}</p>
      </div>
    );
  };

  const cartaoCompra = (cn: CompraNaTela) => {
    const { compra: c, itens, lida, erro } = cn;
    const modo = c.modalidade === "dispensa" ? "" : modoDa(cn);
    const aberta = abertas.has(c.chave);
    const robo = Object.entries(config).some(([k, v]) => v.ligado && k.startsWith(`${c.chave}:`));
    const emLances = itens.some((i) => EM_DISPUTA.has(i.fase));
    const abaAtual = abaItens[c.chave] ?? (emLances ? "disputa" : itens.some((i) => abaDoItem(i.fase) === "aguardando") ? "aguardando" : "disputa");
    const conta = (a: string) => itens.filter((i) => abaDoItem(i.fase) === a).length;
    const atraso = (agora - lidoEm) / 1000;
    return (
      <article key={c.chave} className={`compra-disputa ${aberta ? "aberta" : ""}`}>
        <button
          className="compra-disputa-topo"
          onClick={() => {
            mexidas.current.add(c.chave);
            setAbertas((s) => {
              const n = new Set(s);
              if (n.has(c.chave)) n.delete(c.chave);
              else n.add(c.chave);
              return n;
            });
          }}
          aria-expanded={aberta}
        >
          <span>
            <strong>
              {c.titulo}
              {c.uasg && ` | UASG ${c.uasg}`}
              {c.orgao && ` - ${c.orgao}`}
            </strong>
            <span className="chips-compra">
              {modo ? (
                <span className={`chip modo-disputa ${modo}`} title={modo === "aberto-fechado" ? "Quem vai para a etapa fechada: o 1º e quem estiver até 10% acima dele" : undefined}>
                  {NOMES_MODO[modo]}
                </span>
              ) : (
                c.modoDisputa && <span className="chip">{c.modoDisputa}</span>
              )}
              {!lida && <span className="chip">Verificando…</span>}
              {emLances && <span className="chip azul">Itens em fase de lances</span>}
              {robo && <span className="chip verde">Robô ligado</span>}
            </span>
          </span>
          <ChevronDown className="seta" />
        </button>

        {aberta && (
          <div className="compra-disputa-corpo">
            <div className="segmentado pequeno abas-itens-disputa">
              {[
                ["aguardando", "Aguardando disputa"],
                ["disputa", "Em disputa"],
                ["encerrados", "Encerrados"],
              ].map(([a, nome]) => (
                <button key={a} className={abaAtual === a ? "ativo" : ""} onClick={() => setAbaItens((s) => ({ ...s, [c.chave]: a }))}>
                  {nome} ({conta(a)})
                </button>
              ))}
            </div>
            {erro && <p className="alerta erro">{erro}</p>}
            {!lida && (
              <EsqueletoCartoes quantos={2} comAvatar={false} rotulo="Lendo os itens" />
            )}
            {itens
              .filter((i) => abaDoItem(i.fase) === abaAtual)
              .map((i) => {
                if (i.numero < 0 && i.subitens.length) return grupoDisputa(c, i, modo, atraso);
                const k = `${c.chave}:${i.numero}`;
                const cfg = config[k] ?? ITEM_ROBO_PADRAO;
                // 4 casas: a escolha salva ou, sozinho, quando o edital ou os lances têm mais de 2 casas.
                const q4 = cfg.quatroCasas || precisaQuatroCasas(i);
                const restante = i.restanteSeg == null ? null : i.restanteSeg - atraso;
                // Nosso lance abaixo do "melhor" sem situação: valores em bases diferentes (visto em grupo) — não diz quem está na frente.
                const incoerente = !i.situacao && i.melhorLance != null && i.nossoLance != null && i.nossoLance < i.melhorLance - 1e-9;
                // Aberto-fechado sem "Lutar pelo 1º lugar": atrás do 1º, até 5% acima dele, é de propósito (vaga na etapa fechada).
                const naFaixa =
                  modo === "aberto-fechado" && !cfg.lutarPrimeiro && i.situacao === "P" && i.melhorLance != null && i.nossoLance != null && i.nossoLance <= i.melhorLance * (1 + FAIXA_FECHADA / 100) + 1e-9;
                const situacao = naFaixa ? "faixa" : i.situacao === "G" ? "ganhando" : i.situacao === "E" ? "empatado" : i.situacao === "P" ? "perdendo" : "";
                const nosso = !incoerente && i.melhorLance != null && i.nossoLance != null && i.melhorLance >= i.nossoLance;
                const msg = painel?.mensagens[k];
                return (
                  <div key={k} className={`item-disputa ${situacao} ${cfg.ligado ? "robo-ligado" : ""} ${faixaTempo(i.fase, restante)} ${tremendo.has(k) ? "lance-novo" : ""}`}>
                    <div className="item-disputa-titulo">
                      {i.numero < 0 ? (
                        <strong className="titulo-grupo-disputa">
                          <Layers size={16} /> GRUPO {Math.abs(i.numero)}
                          {i.descricao && !/^grupo\s*\d+$/i.test(i.descricao.trim()) && ` - ${i.descricao}`}
                        </strong>
                      ) : (
                        <strong>
                          ITEM {i.numero}
                          {i.descricao && ` - ${i.descricao}`}
                        </strong>
                      )}
                      {situacao && (
                        <span className={`selo-situacao ${situacao}`} title={naFaixa ? `Atrás do 1º, até ${FAIXA_FECHADA}% acima dele: vai para a etapa fechada sem mostrar o seu preço` : undefined}>
                          {naFaixa ? "NA FAIXA DA FECHADA" : situacao.toUpperCase()}
                        </span>
                      )}
                      {incoerente && (
                        <span className="selo-situacao conferir" title="O nosso lance aparece abaixo do melhor lance: os valores vieram em bases diferentes. O robô não dá lance sozinho aqui.">
                          CONFERIR VALORES
                        </span>
                      )}
                      {i.colocacao && (
                        <span className="selo-colocacao" title="Pela última classificação lida">
                          {i.colocacao.posicao}º de {i.colocacao.total}
                        </span>
                      )}
                      <button className="botao secundario pequeno botao-classificacao" onClick={() => setClassificacao({ compra: c.chave, item: i.numero, titulo: i.numero < 0 ? `Grupo ${Math.abs(i.numero)}` : `Item ${i.numero}${i.descricao ? ` - ${i.descricao}` : ""}` })}>
                        <ListOrdered size={14} /> Classificação
                      </button>
                    </div>
                    {i.numero < 0 && <ItensDoGrupo chave={c.chave} grupo={i.numero} automatico={!(robo && emLances)} />}
                    <div className="item-disputa-grade">
                      <label className="campo">
                        <span>lance mínimo (R$)</span>
                        <span className="entrada">
                          <input
                            inputMode="decimal"
                            value={textos[`${k}:minimo`] ?? textoNumero(cfg.minimo)}
                            onChange={(e) => setTextos((t) => ({ ...t, [`${k}:minimo`]: e.target.value }))}
                            onBlur={(e) => !cfg.ligado && mudarItem(k, { minimo: paraNumero(e.target.value) })}
                            onKeyDown={(e) => {
                              if (!cfg.ligado) return;
                              if (e.key === "Enter") {
                                e.preventDefault();
                                aplicarMinimo(k, i);
                              } else if (e.key === "Escape") {
                                setTextos((t) => ({ ...t, [`${k}:minimo`]: textoNumero(cfg.minimo) }));
                              }
                            }}
                            title={cfg.ligado ? "Robô ligado: digite o novo mínimo e aperte Enter ou Aplicar (Esc desfaz). O robô não para." : ""}
                            aria-label={`Lance mínimo do item ${i.numero}`}
                          />
                          {cfg.ligado &&
                            (() => {
                              const digitado = textos[`${k}:minimo`];
                              const novo = digitado != null ? paraNumero(digitado) : null;
                              const mudou = digitado != null && (novo == null || cfg.minimo == null || Math.abs(novo - cfg.minimo) > 1e-9);
                              return mudou ? (
                                <button type="button" className="botao acento pequeno botao-aplicar-minimo" onClick={() => aplicarMinimo(k, i)}>
                                  Aplicar
                                </button>
                              ) : null;
                            })()}
                        </span>
                      </label>
                      {(() => {
                        const desc = descontoDoItem(k, i, cfg);
                        return (
                          <label className="campo">
                            <span>desconto ({desc.tipo === "V" ? "R$" : "%"})</span>
                            <span className="entrada">
                              <input
                                inputMode="decimal"
                                value={desc.texto}
                                onChange={(e) => setTextos((t) => ({ ...t, [`${k}:desconto`]: e.target.value }))}
                                onBlur={(e) => {
                                  const n = paraNumero(e.target.value) ?? 0;
                                  if (!cfg.ligado && !descontoInvalido(desc.tipo, n, i)) mudarItem(k, { desconto: n, tipoDesconto: desc.tipo });
                                }}
                                disabled={cfg.ligado}
                                placeholder={desc.tipo === "V" ? "0,00" : "0"}
                                title={
                                  cfg.ligado
                                    ? "Pare o robô para alterar"
                                    : desc.temEdital
                                      ? `Preenchido com o intervalo mínimo entre lances do edital (${desc.tipo === "V" ? "em R$" : "em %"}). Pode aumentar; menos que isso o Compras.gov.br não aceita.`
                                      : "0 = cobre pelo menor valor permitido (mais lucro)"
                                }
                                aria-label={`Desconto do item ${i.numero} (${desc.tipo === "V" ? "em reais" : "em porcentagem"})`}
                              />
                            </span>
                          </label>
                        );
                      })()}
                      <div className={`valor-disputa melhor-lance ${tremendo.has(k) ? "tremer" : ""}`} key={tremendo.has(k) ? `t${tremendo.get(k)}` : "parado"}>
                        <span>Melhor lance</span>
                        <strong className={nosso ? "texto-verde" : "texto-perigo"}>
                          {moeda(i.melhorLance, q4)} {!incoerente && <em className={`selo-quem ${nosso ? "voce" : ""}`}>{nosso ? "VOCÊ" : "CONCORRENTE"}</em>}
                        </strong>
                      </div>
                      <div className="valor-disputa">
                        <span>Meu lance</span>
                        <strong className={nosso ? "texto-verde" : "texto-perigo"}>{moeda(i.nossoLance, q4)}</strong>
                      </div>
                      <div className={`cronometro-disputa ${faixaTempo(i.fase, restante)}`} title="Tempo que falta para a etapa terminar">
                        <span>{i.fase === "AL" ? "aleatório" : restante != null ? relogio(restante) : "—"}</span>
                        {i.fase !== "AL" && restante != null && (
                          <small>
                            termina às{" "}
                            {new Date(i.fimEm ?? Date.now() + restante * 1000).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", second: "2-digit" })}
                          </small>
                        )}
                      </div>
                      <button
                        className={`botao-robo ${cfg.ligado ? "ligado" : ""}`}
                        onClick={() => alternarRobo(k, i)}
                        aria-label={cfg.ligado ? `Parar o robô no item ${i.numero}` : `Ligar o robô no item ${i.numero}`}
                        title={cfg.ligado ? "Parar o robô" : "Ligar o robô"}
                      >
                        {cfg.ligado ? <Square /> : <Play />}
                      </button>
                    </div>
                    <div className="item-disputa-opcoes">
                      {c.modalidade === "dispensa" && (
                        <label
                          title={
                            precisaQuatroCasas(i) && !cfg.quatroCasas
                              ? "O intervalo do edital ou os lances deste item têm mais de 2 casas decimais: o robô já usa 4 casas sozinho."
                              : "Lances com 4 casas decimais (ex.: R$ 979,9875) em vez de centavos."
                          }
                        >
                          <input
                            type="checkbox"
                            checked={q4}
                            disabled={precisaQuatroCasas(i) && !cfg.quatroCasas}
                            onChange={(e) => mudarItem(k, { quatroCasas: e.target.checked })}
                          />{" "}
                          Permitir lances com 4 casas decimais
                        </label>
                      )}
                      {modo === "aberto-fechado" && (
                        <label
                          className="opcao-lutar-primeiro"
                          title={`Aberto e fechado: vão para a etapa fechada o 1º e quem estiver até 10% acima dele. Desmarcado (padrão), o robô fica ATRÁS do 1º, até ${FAIXA_FECHADA}% acima dele: entra na etapa fechada sem mostrar o seu preço — quem está em 1º acha que já ganhou e tende a dar um lance fechado menos agressivo. Marcado, o robô disputa o 1º lugar até a etapa fechada.`}
                        >
                          <input type="checkbox" checked={!!cfg.lutarPrimeiro} onChange={(e) => mudarItem(k, { lutarPrimeiro: e.target.checked })} /> Lutar pelo 1º lugar
                          {!cfg.lutarPrimeiro && <span className="texto-fraco"> (desmarcado: fica até {FAIXA_FECHADA}% atrás do 1º para ir à etapa fechada sem mostrar o seu preço)</span>}
                        </label>
                      )}
                      {c.modalidade !== "dispensa" && modo !== "aberto-fechado" && (
                        <label title="Em qualquer posição: nos 10 segundos finais o robô dá um lance só do intervalo mínimo abaixo do SEU próprio lance e não cobre os concorrentes. O cronômetro do pregão é prorrogado e a disputa se estende — quem está na frente acha que já ganhou e para de acompanhar. Quando quiser atacar, desmarque: o robô volta a disputar na hora. Para no seu mínimo. (Lances com 4 casas decimais agora são automáticos quando o edital pede.)">
                          <input type="checkbox" checked={!!cfg.ganharTempo} onChange={(e) => mudarItem(k, { ganharTempo: e.target.checked })} /> Ganhar tempo (só o intervalo mínimo sobre o seu lance nos 10 s finais, sem cobrir ninguém — desmarque para atacar)
                        </label>
                      )}
                      <label>
                        <input type="checkbox" checked={cfg.naoAguardar} onChange={(e) => mudarItem(k, { naoAguardar: e.target.checked })} /> Não esperar os últimos{" "}
                        {SEGUNDOS_FINAIS} segundos para cobrir
                      </label>
                    </div>
                    {i.fase === "LF" &&
                      (() => {
                        const nome = painel?.enumsRodada?.[i.situacaoRodada] ?? "";
                        const naoConvocado = /NAO_CONVOCADO/.test(nome);
                        const enviou = /ENVIOU_NOVO_LANCE_FASE_FECHADA|PARTICIPOU_FASE_FECHADA/.test(nome);
                        const ignorou = /IGNOROU/.test(nome);
                        if (naoConvocado) return <p className="etapa-fechada nao">Você não foi convocado para a etapa fechada deste item.</p>;
                        if (enviou) return <p className="etapa-fechada ok">Lance fechado enviado. Agora é aguardar o resultado.</p>;
                        if (ignorou) return <p className="etapa-fechada nao">A etapa fechada terminou sem o seu lance.</p>;
                        return (
                          <div className="etapa-fechada">
                            <div>
                              <strong>Etapa fechada{nome === "CONVOCADO" ? ": você foi convocado" : ""}</strong>
                              <span>Lance único e às cegas. Confira o valor e envie você mesmo (sugestão: o seu mínimo).</span>
                            </div>
                            <span className="entrada">
                              <input
                                inputMode="decimal"
                                value={fechada[k] ?? textoNumero(cfg.minimo)}
                                onChange={(e) => setFechada((f) => ({ ...f, [k]: e.target.value }))}
                                aria-label={`Lance fechado do item ${i.numero}`}
                                placeholder="0,00"
                              />
                            </span>
                            <button className="botao acento" disabled={enviandoFechada === k} onClick={() => enviarFechada(k, c.chave, i, q4)}>
                              Enviar lance fechado
                            </button>
                          </div>
                        );
                      })()}
                    {cfg.ligado && <p className="aviso-robo-travado">Robô ligado com mínimo de {moeda(cfg.minimo, q4)}. Para mudar o mínimo sem parar o robô, digite o novo valor e aperte Enter ou Aplicar (Esc desfaz). Para mudar o desconto, pare o robô (■). As opções acima mudam na hora, sem parar.</p>}
                    <div className="item-disputa-rodape">
                      <span className="texto-fraco pequeno">
                        {FASES[i.fase] ?? i.fase}
                        {i.variacaoMinima != null && i.variacaoMinima > 0 && (
                          <> · intervalo mínimo entre lances (edital): {i.tipoVariacao === "P" ? `${textoNumero(i.variacaoMinima)}%` : moeda(i.variacaoMinima, q4)}</>
                        )}
                      </span>
                      <span className={`mensagem-robo ${msg?.erro ? "erro" : ""}`}>{cfg.ligado ? (msg?.texto ?? "Robô ligado") : "Robô parado"}</span>
                    </div>
                    {(() => {
                      // Os 3 últimos lances do robô neste item: hora, valor e a colocação que cada um buscava.
                      const ultimo = painel?.ultimosPorItem?.[k] ?? [...(painel?.lances ?? [])].reverse().find((l) => l.compra === c.chave && l.item === i.numero);
                      const recentes = painel?.recentesPorItem?.[k] ?? (ultimo ? [ultimo] : []);
                      if (!recentes.length) return null;
                      return (
                        <ul className="lances-recentes" aria-label="Últimos lances do robô">
                          {recentes.map((l, n) => {
                            const p = (l as { posicao?: number }).posicao;
                            const tipo = (l as { tipo?: string }).tipo;
                            const objetivo = !l.ok
                              ? `recusado pelo Compras.gov.br${l.mensagem ? `: ${l.mensagem}` : ""}`
                              : tipo === "fechada"
                                ? "lance único da etapa fechada"
                                : tipo === "ganhar-tempo"
                                  ? "lance para ganhar tempo (prorrogar o cronômetro)"
                                : p
                                  ? `lance para ficar em ${p}º lugar`
                                  : "aceito pelo Compras.gov.br";
                            return (
                              <li key={`${l.em}-${n}`} className={`${l.ok ? "ok" : "erro"} ${n === 0 ? "novo" : ""}`}>
                                <span className="hora">{new Date(l.em).toLocaleTimeString("pt-BR")}</span>
                                <b>{moeda(l.valor, q4)}</b>
                                <span>{objetivo}</span>
                              </li>
                            );
                          })}
                        </ul>
                      );
                    })()}
                  </div>
                );
              })}
            {lida && itens.filter((i) => abaDoItem(i.fase) === abaAtual).length === 0 && <p className="texto-fraco pequeno">Nenhum item aqui.</p>}
          </div>
        )}
      </article>
    );
  };

  if (!pode)
    return (
      <section className="cartao">
        <Vazio icone={<TriangleAlert />} titulo="Sem permissão">
          Para usar o robô de lances é preciso ver o orçamento e editar licitações.
        </Vazio>
      </section>
    );

  const fase = painel?.fase ?? "sem-login";
  const passo = (feito: boolean, atual: boolean, texto: string) => (
    <li className={feito ? "feito" : atual ? "atual" : ""}>
      <span className="marca-passo">{feito ? <Check /> : atual ? <RefreshCw className="girando" /> : null}</span>
      {texto}
    </li>
  );

  return (
    <>
      <div className="cabecalho-pagina entrar">
        <div>
          <span className="sobretitulo">Licitações</span>
          <h1>Disputas</h1>
          <p className="texto-suave">
            Robô de lances do Compras.gov.br: recebe cada lance na hora e cobre na mesma hora, até o seu lance mínimo, para ficar na melhor colocação.
          </p>
        </div>
      </div>

      {!ligada && noAplicativo() ? (
        <section className="cartao disputas-aviso entrar">
          <RefreshCw className="girando" />
          <div>
            <h2>Ligando o robô de lances…</h2>
            <p className="texto-suave">
              Você já está no aplicativo Montzion (versão {window.montzionApp?.versao}). O robô liga sozinho em alguns segundos. Se esta mensagem continuar por mais de 1
              minuto, feche o Montzion e abra de novo pelo atalho.
            </p>
          </div>
        </section>
      ) : !ligada && lerDiagnosticoDoApp() ? (
        <AvisoAberturaFalhou />
      ) : !ligada && noAtalhoDoSite() ? (
        <AvisoAtalhoSite />
      ) : !ligada || antigo ? (
        <section className="cartao disputas-aviso entrar">
          <Download />
          <div>
            <h2>{antigo ? "Atualize o aplicativo Montzion" : "O robô funciona pelo aplicativo Montzion (Windows e Mac)"}</h2>
            <p className="texto-suave">
              {antigo
                ? "Esta versão do aplicativo ainda usa o robô antigo. Baixe o instalador e abra: ele atualiza sozinho, sem perder nada."
                : "Abra a plataforma pelo aplicativo Montzion: é nele que o robô roda, recebe os lances em tempo real e responde na hora. Sua senha e seu certificado não passam pela plataforma."}
            </p>
            <a className="botao acento" {...link("/configuracoes/aplicativo")}>
              <Download /> Baixar o aplicativo
            </a>
          </div>
        </section>
      ) : fase === "sem-login" || fase === "aguardando-login" ? (
        // O popup "Entre na sua conta gov.br" abre sozinho por cima; aqui fica só uma linha discreta.
        <SemContaGovBr
          aguardando={fase === "aguardando-login"}
          texto="Entre na sua conta gov.br e as disputas que estão acontecendo aparecem aqui. O mesmo login conecta Cadastradas e Acompanhamento."
        />
      ) : fase === "entrando" || fase === "buscando" || (fase === "erro-lista" && !compras.length) ? (
        <>
        <section className="cartao disputas-aviso entrar">
          {fase === "erro-lista" ? <TriangleAlert /> : <RefreshCw className="girando" />}
          <div>
            <h2>{fase === "erro-lista" ? "Não consegui buscar as disputas" : "Entrando no Compras.gov.br…"}</h2>
            <ol className="passos-login">
              {passo(true, false, "Login no gov.br")}
              {passo(fase !== "entrando", fase === "entrando", "Entrando na sala de disputa")}
              {passo(false, fase === "buscando", "Buscando as disputas que estão acontecendo")}
            </ol>
            {painel?.aviso && <p className={fase === "erro-lista" ? "alerta erro" : "texto-suave"}>{painel.aviso}</p>}
            {(fase === "erro-lista" || /janela/i.test(painel?.aviso ?? "") || (fase === "entrando" && entrandoDesde != null && agora - entrandoDesde > 20_000)) && (
              <div className="linha-acoes">
                {fase === "erro-lista" && (
                  <button className="botao acento" onClick={() => ponte.atualizar().catch((e) => avisar(mensagemDeErro(e), "erro"))}>
                    <RefreshCw /> Tentar de novo
                  </button>
                )}
                <button className="botao secundario" onClick={() => entrar(true)}>
                  Mostrar a janela do Compras.gov.br
                </button>
                <BotaoRecarregarGovBr />
                <button className="botao secundario" onClick={copiarDiagnostico}>
                  <ClipboardCopy /> Copiar diagnóstico
                </button>
              </div>
            )}
          </div>
        </section>
        {/* Enquanto busca as disputas: o lugar delas já aparece carregando (em vez de vazio). */}
        {fase !== "erro-lista" && <EsqueletoCartoes quantos={3} rotulo="Buscando as disputas" />}
        </>
      ) : (
        <>
          <div className="disputas-topo">
            <div className="segmentado pequeno">
              <button className={aba === "pregao" ? "ativo" : ""} onClick={() => setAba("pregao")}>
                Pregões eletrônicos
              </button>
              <button className={aba === "dispensa" ? "ativo" : ""} onClick={() => setAba("dispensa")}>
                Dispensas eletrônicas
              </button>
            </div>
            <span className={`chip ${painel?.tempoReal ? "verde" : "amarelo"}`} title={painel?.tempoReal ? "Recebendo cada lance na hora" : "Sem o canal em tempo real: consultando o Compras.gov.br"}>
              <Zap size={13} /> {painel?.tempoReal ? "Tempo real" : "Consultando"}
            </span>
            {ultimoLance && (
              <span className="texto-fraco pequeno" title="Tempo entre o lance do concorrente chegar e o nosso lance sair">
                último lance em {ultimoLance.reacaoMs} ms
              </span>
            )}
            <span className="texto-fraco pequeno">
              {new Date(agora).toLocaleString("pt-BR", { timeZone: "America/Sao_Paulo" })} (horário de Brasília)
            </span>
            <button
              className={`botao-icone ${som ? "" : "desligado"}`}
              onClick={() => {
                const novo = !som;
                setSom(novo);
                try {
                  localStorage.setItem("disputas-som", novo ? "1" : "0");
                } catch {
                  /* sem armazenamento: vale só nesta tela */
                }
                if (novo) tocar("aviso");
              }}
              aria-label={som ? "Desligar os avisos sonoros" : "Ligar os avisos sonoros"}
              title={som ? "Avisos sonoros ligados (2 min, 1 min, 30 s, 10 s e lance novo)" : "Avisos sonoros desligados"}
            >
              {som ? <Volume2 /> : <VolumeX />}
            </button>
            <button className="botao-icone" onClick={() => ponte.atualizar().catch((e) => avisar(mensagemDeErro(e), "erro"))} aria-label="Atualizar disputas" title="Atualizar disputas">
              <RefreshCw />
            </button>
          </div>

          {fase === "erro-lista" && painel?.aviso && <p className="alerta erro">{painel.aviso}</p>}
          {conexaoRuim && (
            <p className="alerta erro alerta-conexao">
              <TriangleAlert size={16} /> Robô ligado, mas a ligação com o Compras.gov.br está instável
              {painel?.fase === "sem-login" || painel?.conectado === false ? " (sessão expirada: clique em Entrar com gov.br)" : ""}. Confira a internet e o
              aplicativo.
            </p>
          )}

          {conferindo > 0 && (
            <p className="conferindo-disputas">
              <RefreshCw size={14} className="girando" /> Conferindo {conferindo} compra(s) no Compras.gov.br…
            </p>
          )}
          {ativas.length === 0 && conferindo > 0 ? (
            // Ainda conferindo as compras: o lugar das disputas fica carregando (antes ficava vazio e as disputas
            // apareciam de uma vez, com corte seco).
            <EsqueletoCartoes quantos={Math.min(conferindo, 4)} rotulo="Conferindo as compras" />
          ) : ativas.length === 0 ? (
            <section className="cartao">
              <Vazio icone={<TriangleAlert />} titulo={`Nenhuma ${aba === "pregao" ? "disputa de pregão" : "dispensa"} acontecendo agora`}>
                Quando uma disputa sua começar no Compras.gov.br, ela aparece aqui sozinha.
                {(painel?.descartadas ?? 0) > 0 && ` ${painel!.descartadas} compra(s) já encerrada(s), revogada(s) ou deserta(s) ficaram de fora.`}
              </Vazio>
            </section>
          ) : (
            <>
              <div className="lista-disputas">{ativas.map(cartaoCompra)}</div>
              {conferindo > 0 && <EsqueletoCartoes quantos={Math.min(conferindo, 2)} rotulo="Conferindo mais compras" />}
            </>
          )}
          {semDisputa.length > 0 && (
            <details className="sem-disputa">
              <summary>
                <ChevronDown className="seta" /> Sem disputa agora ({semDisputa.length})
                <span className="texto-fraco pequeno"> · se a disputa começar, ela sobe sozinha</span>
              </summary>
              <div className="lista-disputas">{semDisputa.map(cartaoCompra)}</div>
            </details>
          )}
        </>
      )}
      {ligada && (
        <footer className="rodape-diagnostico">
          <span className="texto-fraco pequeno">
            Enquanto o robô está sendo aprimorado: o diagnóstico traz o que o robô viu e fez, com a hora em milissegundos (ligar, captcha, classificação,
            lance). Copie e mande para o suporte. Não tem senhas, chaves nem CPF/CNPJ.
          </span>
          <div className="botoes-diagnostico">
            <button className="botao secundario" onClick={copiarDiagnostico}>
              <ClipboardCopy /> Copiar diagnóstico
            </button>
            <button className="botao secundario" onClick={() => setTesteRobo(true)} title="Mede a velocidade do caminho do lance, procura erros e sugere ajustes. Não envia lance.">
              <Gauge /> Testar o robô
            </button>
            <button className="botao secundario" onClick={() => setVerRelatorios(true)} title="O aplicativo salva um relatório completo de cada disputa quando ela termina: resultado, tempos de reação e a linha do tempo inteira.">
              <FileText /> Relatórios das disputas
            </button>
          </div>
        </footer>
      )}
      {testeRobo && <JanelaTesteRobo aoFechar={() => setTesteRobo(false)} />}
      {verRelatorios && <JanelaRelatorios aoFechar={() => setVerRelatorios(false)} />}
      {resultadosNaTela && resultadosNaTela.length > 0 && (
        <JanelaResultados resultados={resultadosNaTela} compras={compras} aoFechar={() => setResultadosNaTela(null)} />
      )}
      {classificacao && <JanelaClassificacao {...classificacao} quatro={(config[`${classificacao.compra}:${classificacao.item}`] ?? ITEM_ROBO_PADRAO).quatroCasas} aoFechar={() => setClassificacao(null)} />}
    </>
  );
}

/** Relatórios das disputas: um por item, salvo pelo aplicativo quando a disputa termina. Abre e copia para o suporte. */
function JanelaRelatorios({ aoFechar }: { aoFechar: () => void }) {
  const [lista, setLista] = useState<RelatorioDisputa[] | null>(null);
  const [erro, setErro] = useState("");
  const [aberto, setAberto] = useState<{ nome: string; texto: string } | null>(null);
  useEffect(() => {
    ponte
      .relatorios()
      .then((r) => setLista(r.relatorios ?? []))
      .catch((e) => {
        const msg = mensagemDeErro(e);
        setErro(/desconhecido/i.test(msg) ? "Atualize o aplicativo para ver os relatórios das disputas." : msg);
      });
  }, []);
  async function abrir(nome: string) {
    try {
      const r = await ponte.relatorio(nome);
      if (r.erro || !r.texto) throw new Error(r.erro || "Relatório vazio.");
      setAberto({ nome, texto: r.texto });
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    }
  }
  async function copiar(texto: string) {
    try {
      await navigator.clipboard.writeText(texto);
      avisar("Relatório copiado. Cole na conversa com o suporte.");
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    }
  }
  return (
    <Modal titulo={aberto ? "Relatório da disputa" : "Relatórios das disputas"} aoFechar={aoFechar}>
      {aberto ? (
        <div className="relatorio-disputa">
          <div className="linha-acoes">
            <button className="botao secundario" onClick={() => setAberto(null)}>
              ‹ Voltar
            </button>
            <button className="botao acento" onClick={() => copiar(aberto.texto)}>
              <ClipboardCopy /> Copiar relatório
            </button>
          </div>
          <pre className="texto-relatorio">{aberto.texto}</pre>
        </div>
      ) : erro ? (
        <p className="alerta erro">{erro}</p>
      ) : !lista ? (
        <EsqueletoCartoes quantos={3} comAvatar={false} rotulo="Lendo os relatórios" />
      ) : !lista.length ? (
        <p className="texto-suave">
          Nenhum relatório ainda. Quando a disputa de um item seu terminar, o aplicativo salva aqui o resultado, os tempos de reação do robô e a linha do tempo completa.
        </p>
      ) : (
        <ul className="lista-relatorios">
          {lista.map((r) => (
            <li key={r.nome}>
              <button className="item-relatorio" onClick={() => abrir(r.nome)}>
                <strong>{r.titulo || r.nome}</strong>
                <span>{r.resultado}</span>
                <small>{new Date(r.em).toLocaleString("pt-BR")}</small>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}

/** Teste do robô: velocidade de cada parte do caminho do lance, erros de configuração e sugestões (com a conta
 *  gov.br já logada no aplicativo). Não envia lance. */
function JanelaTesteRobo({ aoFechar }: { aoFechar: () => void }) {
  const [estado, setEstado] = useState<{ r?: ResultadoTesteRobo; erro?: string; ponteMs?: number } | null>(null);
  const rodada = useRef(0);
  const iniciou = useRef(false);
  const testar = async () => {
    const minha = ++rodada.current; // só a última rodada mostra o resultado
    setEstado(null);
    // Página ↔ aplicativo: 5 idas e voltas pela ponte (é por ela que o "ligar" e as opções chegam ao robô).
    const tempos: number[] = [];
    for (let i = 0; i < 5; i++) {
      const t0 = performance.now();
      try {
        await ponte.painel();
        tempos.push(performance.now() - t0);
      } catch {
        /* sem ponte: o teste do aplicativo avisa */
      }
    }
    const ponteMs = tempos.length ? Math.round(tempos.sort((a, b) => a - b)[Math.floor(tempos.length / 2)]) : undefined;
    try {
      const r = await ponte.testarRobo();
      if (minha !== rodada.current) return;
      if (r.erro) setEstado({ erro: r.erro, ponteMs });
      else setEstado({ r, ponteMs });
    } catch (e) {
      if (minha !== rodada.current) return;
      const msg = mensagemDeErro(e);
      setEstado({ erro: /desconhecido/i.test(msg) ? "Atualize o aplicativo para usar o teste do robô." : msg, ponteMs });
    }
  };
  useEffect(() => {
    if (iniciou.current) return; // o React (em desenvolvimento) roda o efeito duas vezes
    iniciou.current = true;
    testar();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const itens = estado?.r?.itens ?? [];
  const grupos = [...new Set(itens.map((i) => i.grupo))];
  const icone = (e: string) => (e === "ok" ? <Check size={16} /> : e === "erro" ? <CircleX size={16} /> : e === "atencao" ? <TriangleAlert size={16} /> : <Info size={16} />);
  const textoPonte = estado?.ponteMs != null ? `Página ↔ aplicativo: ${estado.ponteMs} ms (mediana de 5)` : "";
  async function copiar() {
    try {
      await navigator.clipboard.writeText([estado?.r?.texto ?? estado?.erro ?? "", textoPonte].filter(Boolean).join("\n"));
      avisar("Resultado do teste copiado.");
    } catch (e) {
      avisar(mensagemDeErro(e), "erro");
    }
  }
  return (
    <Modal titulo="Teste do robô" aoFechar={aoFechar}>
      {!estado ? (
        <p className="texto-suave carregando-linha">
          <RefreshCw className="girando" /> Testando com a sua conta (conexão, captcha, classificação, relógio e a configuração dos itens). Nenhum lance é enviado…
        </p>
      ) : (
        <div className="teste-robo">
          {estado.erro ? <p className="alerta erro">{estado.erro}</p> : <p className="teste-robo-resumo">{estado.r?.resumo}</p>}
          {estado.ponteMs != null && (
            <div className={`teste-robo-linha ${estado.ponteMs > 150 ? "atencao" : "ok"}`}>
              {icone(estado.ponteMs > 150 ? "atencao" : "ok")}
              <div>
                <strong>Página ↔ aplicativo</strong>
                <span>{estado.ponteMs} ms (mediana de 5)</span>
              </div>
            </div>
          )}
          {grupos.map((g) => (
            <section key={g} className="teste-robo-grupo">
              <h4>{g}</h4>
              {itens
                .filter((i) => i.grupo === g)
                .map((i, n) => (
                  <div key={n} className={`teste-robo-linha ${i.estado}`}>
                    {icone(i.estado)}
                    <div>
                      <strong>{i.nome}</strong>
                      <span>{i.valor}</span>
                      {i.dica && <small>{i.dica}</small>}
                    </div>
                  </div>
                ))}
            </section>
          ))}
          <div className="linha-acoes">
            <button className="botao secundario" onClick={testar}>
              <RefreshCw /> Testar de novo
            </button>
            <button className="botao secundario" onClick={copiar}>
              <ClipboardCopy /> Copiar resultado
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
}

/** Classificação do item (melhor lance de cada participante), lida na hora pelo aplicativo no Compras.gov.br. */
function JanelaClassificacao({ compra, item, titulo, quatro, aoFechar }: { compra: string; item: number; titulo: string; quatro: boolean; aoFechar: () => void }) {
  const [estado, setEstado] = useState<{ posicoes?: { valor: number; nosso: boolean }[]; erro?: string; em?: number } | null>(null);
  const ler = () => {
    setEstado(null);
    ponte
      .classificacao(compra, item)
      .then((r) => setEstado(r))
      .catch((e) => setEstado({ erro: mensagemDeErro(e) }));
  };
  useEffect(ler, [compra, item]);
  return (
    <Modal titulo={`Classificação · ${titulo}`} aoFechar={aoFechar}>
      {!estado ? (
        <EsqueletoLinhas linhas={6} rotulo="Lendo a classificação no Compras.gov.br" />
      ) : estado.erro ? (
        <p className="alerta erro">{estado.erro}</p>
      ) : !estado.posicoes?.length ? (
        <p className="texto-fraco">Ainda não há lances neste item.</p>
      ) : (
        <>
          <ol className="lista-classificacao">
            {estado.posicoes.map((p, n) => (
              <li key={n} className={p.nosso ? "nosso" : ""}>
                <span className="pos">{n + 1}º</span>
                <span>{p.nosso ? "Você" : "Concorrente"}</span>
                <b>{moeda(p.valor, quatro)}</b>
              </li>
            ))}
          </ol>
          <p className="texto-fraco pequeno">
            Melhor lance de cada participante, como na sala de disputa. Lida às {estado.em ? new Date(estado.em).toLocaleTimeString("pt-BR") : "—"}.
          </p>
        </>
      )}
      <div className="linha-acoes">
        <button className="botao secundario" onClick={ler}>
          <RefreshCw /> Atualizar
        </button>
      </div>
    </Modal>
  );
}

/** Faixa do cronômetro: aviso (≤ 2 min), crítico (≤ 30 s, vermelho) e final (≤ 10 s, pulsando). */
function faixaTempo(fase: string, restante: number | null) {
  if (fase === "AL") return "tempo-final";
  if (restante == null || !EM_DISPUTA.has(fase)) return "";
  if (restante <= SEGUNDOS_FINAIS) return "tempo-final";
  if (restante <= 30) return "tempo-critico";
  if (restante <= 120) return "tempo-aviso";
  return "";
}

let audio: AudioContext | null = null;
/** Bipes curtos (sem arquivo de som): aviso, urgente, final e lance novo. */
function tocar(tipo: "aviso" | "urgente" | "final" | "lance") {
  try {
    audio ??= new AudioContext();
    if (audio.state === "suspended") void audio.resume();
    const notas: Record<typeof tipo, [number, number][]> = {
      aviso: [[880, 0.12], [1175, 0.18]],
      urgente: [[988, 0.1], [988, 0.1], [1319, 0.22]],
      final: [[1319, 0.08], [1568, 0.08], [1319, 0.08], [1568, 0.2]],
      lance: [[660, 0.07]],
    };
    let t = audio.currentTime;
    for (const [freq, dur] of notas[tipo]) {
      const osc = audio.createOscillator();
      const ganho = audio.createGain();
      osc.type = "sine";
      osc.frequency.value = freq;
      ganho.gain.setValueAtTime(0.0001, t);
      ganho.gain.exponentialRampToValueAtTime(tipo === "lance" ? 0.12 : 0.25, t + 0.015);
      ganho.gain.exponentialRampToValueAtTime(0.0001, t + dur);
      osc.connect(ganho).connect(audio.destination);
      osc.start(t);
      osc.stop(t + dur + 0.02);
      t += dur + 0.05;
    }
  } catch {
    /* sem áudio neste navegador */
  }
}

/** Fim das disputas: em que posição ficamos em cada item, agrupado por licitação. */
function JanelaResultados({ resultados, compras, aoFechar }: { resultados: NonNullable<PainelRobo["resultados"]>; compras: CompraNaTela[]; aoFechar: () => void }) {
  const porCompra = new Map<string, typeof resultados>();
  for (const r of resultados) porCompra.set(r.compra, [...(porCompra.get(r.compra) ?? []), r]);
  const titulo = (chave: string) => {
    const c = compras.find((x) => x.compra.chave === chave)?.compra ?? lerCompra({ chaveCompra: chave });
    return c ? [c.titulo, c.orgao].filter(Boolean).join(" · ") : chave;
  };
  return (
    <Modal titulo="Disputas encerradas" aoFechar={aoFechar}>
      <div className="resultados-disputa">
        {[...porCompra.entries()].map(([chave, itens]) => (
          <section key={chave}>
            <h3>{titulo(chave)}</h3>
            <ul>
              {itens
                .sort((a, b) => a.item - b.item)
                .map((r) => (
                  <li key={`${r.item}-${r.em}`} className={r.posicao === 1 ? "primeiro" : r.posicao > 0 && r.posicao <= 3 ? "podio" : ""}>
                    <span className="medalha">{r.posicao > 0 ? `${r.posicao}º` : "—"}</span>
                    <div>
                      <strong>
                        Item {r.item}
                        {r.descricao ? ` - ${r.descricao}` : ""}
                      </strong>
                      <span className="texto-fraco pequeno">
                        {r.posicao > 0 ? `${r.posicao}º lugar${r.total ? ` de ${r.total}` : ""}` : "posição não informada"} · seu lance {moeda(r.nosso, false)}
                        {r.posicao !== 1 && r.primeiro != null && ` · 1º lugar com ${moeda(r.primeiro, false)}`}
                      </span>
                    </div>
                  </li>
                ))}
            </ul>
          </section>
        ))}
      </div>
    </Modal>
  );
}

interface ItemDoGrupo {
  numero: number;
  descricao: string;
  quantidade: number | null;
  unidade: string;
  estimado: number | null;
}

/**
 * Itens de dentro de um grupo da disputa: quais são pelo Compras.gov.br (pelo aplicativo, uma vez por compra) e a
 * descrição, quantidade e valor estimado pelos dados abertos. Com o robô ligado em lances nesta compra só lê quando
 * a pessoa pede (não disputa a vez com as leituras do robô).
 */
function ItensDoGrupo({ chave, grupo, automatico }: { chave: string; grupo: number; automatico: boolean }) {
  const [aberto, setAberto] = useState(automatico);
  const [itens, setItens] = useState<ItemDoGrupo[] | null>(null);
  const [erro, setErro] = useState("");
  useEffect(() => {
    if (!aberto || itens) return;
    let vivo = true;
    type Oficial = { numeroItemCompra?: number; descricaoResumida?: string; quantidade?: number; unidadeMedida?: string; valorUnitarioEstimado?: number; orcamentoSigiloso?: boolean };
    Promise.all([gruposDaCompra(chave), api<{ resultado?: Oficial[] }>(`/mercado/itens-compra?chave=${chave}`).catch(() => null)])
      .then(([grupos, oficiais]) => {
        if (!vivo) return;
        const g = grupos.find((x) => x.numero === grupo);
        if (!g) return setErro("Não consegui ler agora quais itens estão neste grupo.");
        const porNumero = new Map((oficiais?.resultado ?? []).map((o) => [Number(o.numeroItemCompra), o]));
        setItens(
          g.itens.map((n) => {
            const o = porNumero.get(n);
            return {
              numero: n,
              descricao: o?.descricaoResumida?.trim() ?? "",
              quantidade: o?.quantidade ?? null,
              unidade: o?.unidadeMedida ?? "",
              estimado: o && o.orcamentoSigiloso !== true && o.valorUnitarioEstimado ? o.valorUnitarioEstimado : null,
            };
          }),
        );
      })
      .catch(() => vivo && setErro("Não consegui ler agora quais itens estão neste grupo."));
    return () => {
      vivo = false;
    };
  }, [aberto, chave, grupo, itens]);
  return (
    <div className={`itens-grupo-disputa ${aberto ? "aberto" : ""}`}>
      <button type="button" className="itens-grupo-disputa-topo" onClick={() => setAberto((a) => !a)} aria-expanded={aberto}>
        <Layers size={14} /> {itens ? `${itens.length} itens neste grupo` : "Itens deste grupo"}
        <ChevronDown size={14} className="seta" />
      </button>
      {aberto &&
        (erro ? (
          <p className="texto-fraco pequeno">{erro}</p>
        ) : !itens ? (
          <EsqueletoLinhas linhas={3} rotulo="Lendo os itens do grupo" />
        ) : (
          <ul>
            {itens.map((x) => (
              <li key={x.numero}>
                <span className="numero-item-grupo">{x.numero}</span>
                <span className="descricao-item-grupo">{x.descricao || `Item ${x.numero}`}</span>
                <span className="texto-fraco pequeno">
                  {x.quantidade != null && `${x.quantidade.toLocaleString("pt-BR")} ${x.unidade}`.trim()}
                  {x.estimado != null && ` · estimado ${moeda(x.estimado, false)} un.`}
                </span>
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}
