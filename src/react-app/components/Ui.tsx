import { CircleAlert, CircleCheck, ShieldCheck, X } from "lucide-react";
import { createPortal } from "react-dom";
import { EsqueletoCartoes, EsqueletoKpis, EsqueletoLinhas, EsqueletoPagina, EsqueletoQuadro, EsqueletoTabela } from "./Esqueleto";
import {
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
  useEffect,
  useRef,
  useState,
} from "react";

// ---------------- Janela (modal) ----------------

export function Modal({
  titulo,
  aoFechar,
  children,
  largo = false,
  classe = "",
}: {
  titulo: string;
  aoFechar: () => void;
  children: ReactNode;
  largo?: boolean;
  /** Classe extra na janela (ex.: animação de abertura mais marcada). */
  classe?: string;
}) {
  const fundo = useRef<HTMLDivElement>(null);
  const fechar = useRef(aoFechar);
  fechar.current = aoFechar;
  useEffect(() => {
    // Com uma janela aberta por cima de outra, o Esc fecha só a de cima — e só uma por tecla (a de cima pode sumir
    // da tela antes de a de baixo receber a mesma tecla).
    const aoTeclar = (e: KeyboardEvent) => {
      const marcado = e as KeyboardEvent & { montzionModalFechou?: boolean };
      if (e.key !== "Escape" || marcado.montzionModalFechou) return;
      const todas = document.querySelectorAll(".modal-fundo");
      if (todas[todas.length - 1] === fundo.current) {
        marcado.montzionModalFechou = true;
        fechar.current();
      }
    };
    window.addEventListener("keydown", aoTeclar);
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", aoTeclar);
      if (!document.querySelector(".modal-fundo")) document.body.style.overflow = "";
    };
  }, []);

  // Renderiza direto no <body> para ficar sempre por cima do topo e do menu.
  return createPortal(
    <div ref={fundo} className="modal-fundo" onMouseDown={(e) => e.target === e.currentTarget && aoFechar()}>
      <div className={`modal ${largo ? "largo" : ""} ${classe}`} role="dialog" aria-modal="true" aria-label={titulo}>
        <div className="modal-topo">
          <h2>{titulo}</h2>
          <button className="botao-icone" onClick={aoFechar} aria-label="Fechar">
            <X />
          </button>
        </div>
        {children}
      </div>
    </div>,
    document.body,
  );
}

// ---------------- Campos extras ----------------

interface SelectProps extends SelectHTMLAttributes<HTMLSelectElement> {
  rotulo: string;
  opcoes: (string | { valor: string | number; texto: string })[];
  vazio?: string;
}

export function CampoSelect({ rotulo, opcoes, vazio, id, ...resto }: SelectProps) {
  const idCampo = id ?? resto.name;
  return (
    <div className="campo">
      <label htmlFor={idCampo}>
        <span className="texto-suave pequeno">{rotulo}</span>
      </label>
      <select id={idCampo} {...resto}>
        {vazio !== undefined && <option value="">{vazio}</option>}
        {opcoes.map((o) =>
          typeof o === "string" ? (
            <option key={o} value={o}>
              {o}
            </option>
          ) : (
            <option key={o.valor} value={o.valor}>
              {o.texto}
            </option>
          ),
        )}
      </select>
    </div>
  );
}

interface AreaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  rotulo: string;
}

export function CampoArea({ rotulo, id, ...resto }: AreaProps) {
  const idCampo = id ?? resto.name;
  return (
    <div className="campo">
      <label htmlFor={idCampo}>
        <span className="texto-suave pequeno">{rotulo}</span>
      </label>
      <textarea id={idCampo} rows={4} {...resto} />
    </div>
  );
}

export function Interruptor({
  ligado,
  aoMudar,
  rotulo,
}: {
  ligado: boolean;
  aoMudar: (v: boolean) => void;
  rotulo: string;
}) {
  return (
    <label className="interruptor">
      <input type="checkbox" checked={ligado} onChange={(e) => aoMudar(e.target.checked)} />
      <span className="trilho" aria-hidden="true" />
      <span>{rotulo}</span>
    </label>
  );
}

// ---------------- Estados vazios e carregando ----------------

export function Vazio({ icone, titulo, children }: { icone: ReactNode; titulo: string; children?: ReactNode }) {
  return (
    <div className="vazio-bloco">
      <span className="icone-brilho grande">{icone}</span>
      <strong>{titulo}</strong>
      {children && <div className="texto-suave pequeno">{children}</div>}
    </div>
  );
}

/**
 * Carregando: esqueleto (blocos que pulsam) no formato do que vai aparecer — página, quadro, cartões, tabela ou
 * linhas. Só aparece depois de um instante (carregamento rápido não pisca) e o conteúdo entra no mesmo lugar.
 */
export function Carregando({ tipo = "pagina", linhas }: { tipo?: "pagina" | "quadro" | "cartoes" | "tabela" | "linhas" | "kpis"; linhas?: number } = {}) {
  const [mostrar, setMostrar] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setMostrar(true), 120);
    return () => clearTimeout(t);
  }, []);
  if (!mostrar) return <div className="carregando bloco espera" aria-busy="true" />;
  switch (tipo) {
    case "quadro":
      return <EsqueletoQuadro />;
    case "cartoes":
      return <EsqueletoCartoes quantos={linhas ?? 3} />;
    case "tabela":
      return <EsqueletoTabela linhas={linhas ?? 5} />;
    case "linhas":
      return <EsqueletoLinhas linhas={linhas ?? 3} />;
    case "kpis":
      return <EsqueletoKpis />;
    default:
      return <EsqueletoPagina />;
  }
}

// ---------------- Selo de assinatura digital ----------------

export function SeloAssinado({ arquivo }: { arquivo: { assinado_em?: number | null; assinatura_titular?: string | null; assinado_por_nome?: string | null } }) {
  if (!arquivo.assinado_em) return null;
  const quando = new Date(arquivo.assinado_em).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" });
  const detalhe = [
    arquivo.assinatura_titular && `Certificado: ${arquivo.assinatura_titular}`,
    arquivo.assinado_por_nome && `Assinado por ${arquivo.assinado_por_nome}`,
    quando,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <span className="selo-assinado" title={detalhe}>
      <ShieldCheck /> Assinado digitalmente
    </span>
  );
}

// ---------------- Avisos rápidos (toast) ----------------

type Aviso = { id: number; texto: string; tipo: "sucesso" | "erro" };

export function avisar(texto: string, tipo: Aviso["tipo"] = "sucesso") {
  window.dispatchEvent(new CustomEvent("aviso", { detail: { texto, tipo } }));
}

export function Avisos() {
  const [avisos, setAvisos] = useState<Aviso[]>([]);
  useEffect(() => {
    let contador = 0;
    const aoAvisar = (e: Event) => {
      const { texto, tipo } = (e as CustomEvent).detail;
      const id = ++contador;
      // O mesmo aviso de novo (ex.: clicou várias vezes): troca o que já está na tela em vez de empilhar cópias.
      setAvisos((a) => [...a.filter((x) => !(x.texto === texto && x.tipo === tipo)), { id, texto, tipo }]);
      setTimeout(() => setAvisos((a) => a.filter((x) => x.id !== id)), 4500);
    };
    window.addEventListener("aviso", aoAvisar);
    return () => window.removeEventListener("aviso", aoAvisar);
  }, []);

  return (
    <div className="avisos" aria-live="polite">
      {avisos.map((a) => (
        <div key={a.id} className={`aviso ${a.tipo}`}>
          {a.tipo === "erro" ? <CircleAlert /> : <CircleCheck />}
          <span>{a.texto}</span>
        </div>
      ))}
    </div>
  );
}
