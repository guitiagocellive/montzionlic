import { TriangleAlert } from "lucide-react";
import { noAtalhoDoSite } from "../robo/ponte";
import { BotaoDiagnosticoAbertura } from "./DiagnosticoAbertura";

/**
 * Aviso quando a plataforma está aberta pelo atalho do site (instalado pelo Chrome/Edge) e não pelo aplicativo
 * Montzion: os dois têm o mesmo nome e ícone, mas só o aplicativo tem o robô de lances.
 */
export function AvisoAtalhoSite() {
  if (!noAtalhoDoSite()) return null;
  const mac = /Macintosh|Mac OS X/i.test(navigator.userAgent);
  return (
    <section className="cartao alerta-atalho-site">
      <h2>
        <TriangleAlert size={18} /> Esta janela é o atalho do site, não o aplicativo Montzion
      </h2>
      <p className="texto-suave">
        Ela foi instalada pelo {mac ? "Chrome" : "Chrome/Edge"} ("Instalar Montzion") e tem o mesmo nome e ícone, mas é só o site: aqui o robô de
        lances não funciona.
      </p>
      <ol className="passos-app">
        <li>
          Feche esta janela e abra o Montzion {mac ? "pela pasta Aplicativos (ou pelo Launchpad)" : "pelo atalho da área de trabalho ou do menu Iniciar"}. Se ainda
          não tem o aplicativo, baixe abaixo.
        </li>
        <li>
          Para não confundir de novo, remova o atalho do site: nesta janela, clique nos <strong>⋮</strong> no alto à direita →{" "}
          <strong>Desinstalar Montzion</strong> (ou, no {mac ? "Chrome" : "navegador"}, abra <strong>chrome://apps</strong>, clique com o botão direito no Montzion →{" "}
          <strong>Remover</strong>). O aplicativo de verdade não é afetado.
        </li>
        {mac && (
          <li>
            No Dock, se o Montzion estiver fixado, clique com o botão direito nele → <strong>Opções</strong> → desmarque <strong>Manter no Dock</strong> e fixe de
            novo depois de abrir pela pasta Aplicativos.
          </li>
        )}
      </ol>
      <p className="texto-suave pequeno">
        Abriu esta janela clicando no Montzion da pasta Aplicativos? Então o aplicativo não conseguiu abrir a janela dele: copie o diagnóstico e
        mande para o suporte.
      </p>
      <BotaoDiagnosticoAbertura />
    </section>
  );
}
