import { Component, type ErrorInfo, type ReactNode } from "react";
import { ehErroDeVersaoNova, recarregarParaVersaoNova } from "../versaoNova";

/**
 * Se uma tela quebrar (erro no meio do desenho), mostra o erro com "Tentar de novo" em vez da tela branca, e a
 * pessoa pode copiar os detalhes para o suporte. O resto da plataforma (menu, outras telas) continua funcionando.
 */
export class ErroDaTela extends Component<{ children: ReactNode }, { erro: Error | null; detalhes: string }> {
  state = { erro: null as Error | null, detalhes: "" };

  static getDerivedStateFromError(erro: Error) {
    return { erro };
  }

  componentDidCatch(erro: Error, info: ErrorInfo) {
    // Arquivo da página antiga que sumiu com a versão nova do site: recarrega sozinho (uma vez).
    if (ehErroDeVersaoNova(erro) && recarregarParaVersaoNova()) return;
    const pilha = (erro.stack ?? "").split("\n").slice(0, 6).join("\n");
    const componentes = (info.componentStack ?? "").split("\n").filter(Boolean).slice(0, 6).join("\n");
    this.setState({ detalhes: `${location.pathname}\n${erro.name}: ${erro.message}\n${pilha}\nComponentes:${componentes}` });
    console.error("Tela quebrou:", erro, info.componentStack);
  }

  render() {
    if (!this.state.erro) return this.props.children;
    if (ehErroDeVersaoNova(this.state.erro) && !this.state.detalhes) {
      return (
        <section className="cartao erro-da-tela">
          <h2>Atualizando a plataforma…</h2>
          <p className="texto-suave">Saiu uma versão nova da plataforma. A página está recarregando sozinha.</p>
        </section>
      );
    }
    return (
      <section className="cartao erro-da-tela">
        <h2>Algo deu errado nesta tela</h2>
        <p className="texto-suave">
          A tela encontrou um erro e parou. Os seus dados estão salvos. Clique em <strong>Tentar de novo</strong>; se voltar a acontecer, copie os
          detalhes e mande para o suporte.
        </p>
        {ehErroDeVersaoNova(this.state.erro) && (
          <p className="texto-suave">
            Parece que saiu uma versão nova da plataforma enquanto esta página estava aberta. Clique em <strong>Recarregar a página</strong>.
          </p>
        )}
        <pre className="erro-da-tela-mensagem">{this.state.erro.message}</pre>
        <div className="linha-acoes">
          <button className="botao acento" onClick={() => this.setState({ erro: null, detalhes: "" })}>
            Tentar de novo
          </button>
          <button className="botao secundario" onClick={() => location.reload()}>
            Recarregar a página
          </button>
          <button className="botao secundario" onClick={() => navigator.clipboard?.writeText(this.state.detalhes || this.state.erro?.message || "").catch(() => {})}>
            Copiar detalhes
          </button>
        </div>
      </section>
    );
  }
}
