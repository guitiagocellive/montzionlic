// Esqueleto de carregamento: blocos cinza que pulsam no lugar onde o conteúdo vai aparecer. Mostra que está
// carregando (em vez de um "nenhum resultado" falso ou da tela vazia) e o conteúdo de verdade entra no mesmo lugar,
// sem pular a tela.
import type { CSSProperties } from "react";

/** Um bloco do esqueleto. Medidas em px ou qualquer valor CSS ("60%"). */
export function Osso({ l, a = 14, r, circulo, className = "", style }: { l?: number | string; a?: number | string; r?: number | string; circulo?: boolean; className?: string; style?: CSSProperties }) {
  return (
    <span
      className={`osso ${circulo ? "circulo" : ""} ${className}`}
      aria-hidden="true"
      style={{ width: l ?? "100%", height: a, ...(circulo ? { width: a } : {}), ...(r != null ? { borderRadius: r } : {}), ...style }}
    />
  );
}

/** Embrulho com o aviso para leitores de tela ("Carregando…") e o pulso. */
function Bloco({ children, className = "", rotulo = "Carregando" }: { children: React.ReactNode; className?: string; rotulo?: string }) {
  return (
    <div className={`esqueleto-bloco ${className}`} role="status" aria-live="polite" aria-busy="true" aria-label={rotulo}>
      {children}
    </div>
  );
}

/** Linhas de texto (parágrafo). */
export function EsqueletoLinhas({ linhas = 3, rotulo }: { linhas?: number; rotulo?: string }) {
  const larguras = ["100%", "92%", "78%", "86%", "64%", "95%"];
  return (
    <Bloco className="esqueleto-linhas" rotulo={rotulo}>
      {Array.from({ length: linhas }, (_, i) => (
        <Osso key={i} l={larguras[i % larguras.length]} a={12} />
      ))}
    </Bloco>
  );
}

/** Lista de cartões: bolinha + três linhas (licitações, disputas, participações, mensagens...). */
export function EsqueletoCartoes({ quantos = 3, comAvatar = true, rotulo }: { quantos?: number; comAvatar?: boolean; rotulo?: string }) {
  return (
    <Bloco className="esqueleto-cartoes" rotulo={rotulo}>
      {Array.from({ length: quantos }, (_, i) => (
        <div key={i} className="esqueleto-cartao">
          {comAvatar && <Osso circulo a={40} />}
          <div className="esqueleto-cartao-texto">
            <Osso l={["78%", "64%", "84%"][i % 3]} a={15} />
            <Osso l={["40%", "52%", "34%"][i % 3]} a={12} />
            <Osso l={["22%", "18%", "26%"][i % 3]} a={12} />
          </div>
          <Osso l={72} a={26} r={999} className="esqueleto-cartao-fim" />
        </div>
      ))}
    </Bloco>
  );
}

/** Números do topo (KPIs). */
export function EsqueletoKpis({ quantos = 4 }: { quantos?: number }) {
  return (
    <Bloco className="esqueleto-kpis">
      {Array.from({ length: quantos }, (_, i) => (
        <div key={i} className="esqueleto-kpi">
          <Osso l="55%" a={11} />
          <Osso l="38%" a={24} />
        </div>
      ))}
    </Bloco>
  );
}

/** Linhas de tabela. */
export function EsqueletoTabela({ linhas = 5, colunas = 4 }: { linhas?: number; colunas?: number }) {
  return (
    <Bloco className="esqueleto-tabela">
      {Array.from({ length: linhas }, (_, i) => (
        <div key={i} className="esqueleto-tabela-linha" style={{ gridTemplateColumns: `2fr repeat(${colunas - 1}, 1fr)` }}>
          {Array.from({ length: colunas }, (_, j) => (
            <Osso key={j} l={j === 0 ? "80%" : "60%"} a={12} />
          ))}
        </div>
      ))}
    </Bloco>
  );
}

/** Quadro (kanban): colunas com cartões. */
export function EsqueletoQuadro({ colunas = 4 }: { colunas?: number }) {
  return (
    <Bloco className="esqueleto-quadro">
      {Array.from({ length: colunas }, (_, i) => (
        <div key={i} className="esqueleto-coluna">
          <Osso l="50%" a={14} />
          {Array.from({ length: 3 - (i % 2) }, (_, j) => (
            <div key={j} className="esqueleto-card-quadro">
              <Osso l="70%" a={13} />
              <Osso l="90%" a={11} />
              <Osso l="45%" a={11} />
            </div>
          ))}
        </div>
      ))}
    </Bloco>
  );
}

/** Página inteira: título, filtros, um bloco grande e cartões (o desenho mais comum das telas). */
export function EsqueletoPagina() {
  return (
    <Bloco className="esqueleto-pagina">
      <Osso l="min(420px, 60%)" a={26} r={10} />
      <div className="esqueleto-chips">
        <Osso circulo a={36} />
        <Osso l={130} a={34} r={999} />
        <Osso l={180} a={34} r={999} />
        <Osso l={96} a={34} r={999} />
      </div>
      <Osso a={120} r={16} />
      <EsqueletoCartoes quantos={3} />
    </Bloco>
  );
}
