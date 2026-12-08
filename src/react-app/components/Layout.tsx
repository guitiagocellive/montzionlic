import { Download, LogOut, MonitorDown, Moon, Settings, ShieldCheck, Sparkle, Sun, TriangleAlert, UserRound } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import type { Usuario } from "../../shared/tipos";
import { api } from "../api";
import { areaDoCaminho, areasPermitidas, type Funcao, funcaoAtiva } from "../navegacao";
import { link, navegar } from "../rota";
import { aplicarTema, modoVisivel, preferenciaAtual } from "../tema";
import { Avatar } from "./Avatar";
import { ErroDaTela } from "./ErroDaTela";
import { Notificacoes } from "./Notificacoes";
import { useFecharAoClicarFora } from "./useFecharAoClicarFora";
import { podeVer } from "../../shared/permissoes";
import { VigiaAcompanhamento } from "../robo/VigiaAcompanhamento";
import { noAplicativo } from "../robo/ponte";
import { abrirPopupGovBr, PopupGovBr, TITULO_CONEXAO, useConexaoGovBr } from "../robo/ConexaoGovBr";

interface Props {
  usuario: Usuario;
  caminho: string;
  aoSair: () => void;
  aoMudarUsuario: (u: Usuario) => void;
  children: ReactNode;
}

// Páginas que atualizam em tempo real (disputas, acompanhamento): sem animações, para não pesar.
const PAGINAS_LEVES = /^\/(disputas|licitacoes\/(acompanhamento|cadastradas))(\/|$)/;

export function Layout({ usuario, caminho, aoSair, aoMudarUsuario, children }: Props) {
  const areas = areasPermitidas(usuario.permissoes);
  const area = areaDoCaminho(caminho, areas);
  const emConfiguracoes = caminho.startsWith("/configuracoes");
  // Fora de uma área (ex.: configurações), o menu lateral mostra a Visão geral.
  const funcoes = (area ?? areas[0])?.funcoes ?? [];

  // No celular a barra de áreas rola de lado: mantém a área atual à vista.
  const abasRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const ativa = abasRef.current?.querySelector<HTMLElement>(".aba.ativa");
    const barra = abasRef.current;
    if (ativa && barra && barra.scrollWidth > barra.clientWidth) {
      barra.scrollTo({ left: ativa.offsetLeft - (barra.clientWidth - ativa.offsetWidth) / 2, behavior: "smooth" });
    }
  }, [area?.chave]);

  // Pílula azul (Cadastradas, Disputas, Acompanhamento): no aplicativo, mostra se a conta gov.br está conectada,
  // pisca em Disputas quando há disputa acontecendo e abre o popup de login nas páginas dela.
  const app = noAplicativo();
  const temPilula = funcoes.some((f) => f.grupo);
  const naPilula = funcoes.some((f) => f.grupo && funcaoAtiva(caminho, f, funcoes));
  const conexao = useConexaoGovBr(app && temPilula, naPilula);
  const blocos: (Funcao | Funcao[])[] = [];
  for (const f of funcoes) {
    const ultimo = blocos[blocos.length - 1];
    if (f.grupo && Array.isArray(ultimo) && ultimo[0].grupo === f.grupo) ultimo.push(f);
    else blocos.push(f.grupo ? [f] : f);
  }
  const itemRail = (f: Funcao) => {
    const Icone = f.icone;
    const ativo = funcaoAtiva(caminho, f, funcoes);
    const disputaAgora = f.caminho === "/disputas" && conexao.emDisputa;
    const rotulo = disputaAgora ? `${f.rotulo}: disputa acontecendo agora` : f.rotulo;
    return (
      <a key={f.caminho} className={`rail-item ${ativo ? "ativo" : ""}`} aria-label={rotulo} aria-current={ativo ? "page" : undefined} {...link(f.caminho)}>
        <Icone aria-hidden="true" />
        {disputaAgora && <span className="rail-indicador-disputa" aria-hidden="true" />}
        <span className="dica">{rotulo}</span>
      </a>
    );
  };

  const [menuAberto, setMenuAberto] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  useFecharAoClicarFora(menuRef, menuAberto, () => setMenuAberto(false));
  const [, forcar] = useState(0);

  async function alternarTema() {
    const novo = modoVisivel() === "escuro" ? "claro" : "escuro";
    aplicarTema({ ...preferenciaAtual(), modo: novo });
    forcar((x) => x + 1);
    try {
      const r = await api<{ usuario: Usuario }>("/conta/perfil", { metodo: "PATCH", corpo: { tema: novo } });
      aoMudarUsuario(r.usuario);
    } catch {
      // o tema já foi aplicado na tela
    }
  }

  async function sair() {
    try {
      await api("/auth/logout", { corpo: {} });
    } finally {
      navegar("/");
      aoSair();
    }
  }

  return (
    <div className="app">
      <aside className="rail" aria-label="Funções">
        <a className="rail-logo" {...link("/")} aria-label="Início">
          <Sparkle strokeWidth={2.2} />
        </a>
        <nav className="rail-nav">
          {blocos.map((b) =>
            Array.isArray(b) ? (
              <div
                key={`grupo-${b[0].caminho}`}
                className={`rail-pilula ${app && conexao.estado !== "conectado" && conexao.estado !== "desconhecido" ? "desconectada" : ""}`}
                role="group"
                aria-label="Compras.gov.br (conta gov.br)"
              >
                {b.map(itemRail)}
                {/* Botão do gov.br: azul claro sozinho (pílula cinza) = precisa entrar; pílula toda azul = conectado. */}
                {app && (
                  <button
                    type="button"
                    className={`rail-item rail-govbr ${conexao.estado}`}
                    aria-label={TITULO_CONEXAO[conexao.estado] || "Conta gov.br"}
                    aria-disabled={conexao.estado === "conectado" || conexao.estado === "conectando"}
                    onClick={() => conexao.estado !== "conectado" && conexao.estado !== "conectando" && abrirPopupGovBr()}
                  >
                    <ShieldCheck aria-hidden="true" />
                    <span className={`rail-govbr-sinal ${conexao.estado}`} aria-hidden="true" />
                    <span className="dica">{TITULO_CONEXAO[conexao.estado] || "Conta gov.br"}</span>
                  </button>
                )}
              </div>
            ) : (
              itemRail(b)
            ),
          )}
          <span className="rail-separador" style={{ marginTop: "auto" }} />
          <a className={`rail-item ${emConfiguracoes ? "ativo" : ""}`} aria-label="Configurações" {...link("/configuracoes")}>
            <Settings aria-hidden="true" />
            <span className="dica">Configurações</span>
          </a>
        </nav>
      </aside>

      <div className="principal">
        <header className="topo">
          <div className="topo-esq">
            <span className="marca-nome">Montzion</span>
          </div>

          <nav className="abas" aria-label="Áreas" ref={abasRef}>
            {areas.map((a) => {
              const Icone = a.icone;
              return (
                <a key={a.chave} className={`aba ${area?.chave === a.chave ? "ativa" : ""}`} {...link(a.funcoes[0].caminho)}>
                  <Icone aria-hidden="true" />
                  <span>{a.rotulo}</span>
                </a>
              );
            })}
          </nav>

          <div className="topo-dir">
            <button className="botao-topo" onClick={alternarTema} aria-label="Alternar tema claro/escuro" title="Tema claro/escuro">
              {modoVisivel() === "escuro" ? <Sun /> : <Moon />}
            </button>
            <Notificacoes />
            {noAplicativo() && podeVer(usuario.permissoes, "licitacoes") && <VigiaAcompanhamento />}
            <a className="botao-topo esconder-celular" {...link("/configuracoes")} aria-label="Configurações">
              <Settings />
            </a>
            <div className="ancora" ref={menuRef}>
              <button className="botao-avatar" onClick={() => setMenuAberto((v) => !v)} aria-label="Menu da conta" aria-expanded={menuAberto}>
                <Avatar nome={usuario.nome} cor={usuario.cor} foto={usuario.foto} />
              </button>
              {menuAberto && (
                <div className="menu-flutuante menu-usuario">
                  <div className="menu-usuario-cabecalho">
                    <Avatar nome={usuario.nome} cor={usuario.cor} foto={usuario.foto} />
                    <div>
                      <strong>{usuario.nome}</strong>
                      <span>{usuario.cargo || usuario.email}</span>
                    </div>
                  </div>
                  <a className="item-menu" {...link("/configuracoes")} onClick={(e) => { setMenuAberto(false); link("/configuracoes").onClick(e); }}>
                    <UserRound /> Meu perfil
                  </a>
                  <a className="item-menu" {...link("/configuracoes/aparencia")} onClick={(e) => { setMenuAberto(false); link("/configuracoes/aparencia").onClick(e); }}>
                    <Settings /> Configurações
                  </a>
                  <a className="item-menu" {...link("/configuracoes/aplicativo")} onClick={(e) => { setMenuAberto(false); link("/configuracoes/aplicativo").onClick(e); }}>
                    <MonitorDown /> Baixar o aplicativo
                  </a>
                  <button className="item-menu" onClick={sair}>
                    <LogOut /> Sair
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>

        <main className="conteudo">
          {app && appDesatualizado() && caminho !== "/configuracoes/aplicativo" && (
            <div className="alerta aviso faixa-atualizar">
              <TriangleAlert />
              <span>
                <strong>Atualize o aplicativo Montzion</strong> (você está na versão {window.montzionApp?.versao}). Em 01/12 o Compras.gov.br mudou os
                endereços dele e esta versão não consegue mais ler disputas, acompanhamento nem cadastrar propostas.
              </span>
              <a className="botao acento pequeno" {...link("/configuracoes/aplicativo")}>
                <Download /> Atualizar
              </a>
            </div>
          )}
          {/* Cada página entra com um leve fade (a chave muda com o caminho). */}
          <div key={caminho} className={PAGINAS_LEVES.test(caminho) ? "pagina-leve" : "pagina-entrar"}>
            <ErroDaTela key={caminho}>{children}</ErroDaTela>
          </div>
        </main>
        {app && temPilula && <PopupGovBr estado={conexao.estado} automatico={naPilula} />}
      </div>
    </div>
  );
}

/** Versão mínima do aplicativo que ainda funciona com o Compras.gov.br (endereços com /api desde 01/12/2026). */
const VERSAO_MINIMA_APP = "3.1.49";

function appDesatualizado() {
  const v = window.montzionApp?.versao;
  if (!v) return false;
  const a = v.split(".").map((n) => parseInt(n, 10) || 0);
  const b = VERSAO_MINIMA_APP.split(".").map((n) => parseInt(n, 10) || 0);
  for (let i = 0; i < Math.max(a.length, b.length); i++) if ((a[i] ?? 0) !== (b[i] ?? 0)) return (a[i] ?? 0) < (b[i] ?? 0);
  return false;
}
