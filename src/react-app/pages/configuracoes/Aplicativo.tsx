import { Apple, CheckCircle2, Download, Loader2, MonitorDown, MonitorSmartphone, RefreshCw, ShieldAlert, Sparkles } from "lucide-react";
import { useEffect, useState } from "react";
import { noAplicativo, noComputador, ponte, temPonte } from "../../robo/ponte";
import { AvisoAtalhoSite } from "../../components/AvisoAtalhoSite";
import { AvisoAberturaFalhou, BotaoDiagnosticoAbertura } from "../../components/DiagnosticoAbertura";
import { guardarEscolha, lerEscolha } from "../../robo/AbrirNoAplicativo";

/** versao: Windows. mac: versão publicada para Mac (sem ela, o Mac ainda não tem download). */
type VersaoPublicada = { versao: string; data?: string; novidades?: string[]; mac?: string };

const LINK_WINDOWS = "/downloads/Montzion-Instalador.exe";
const LINK_MAC = "/downloads/Montzion-Mac.zip";
const LINK_MAC_DMG = "/downloads/Montzion-Mac.dmg";

/** Computador Mac (não iPhone/iPad). */
const ehMac = () => /Macintosh|Mac OS X/i.test(navigator.userAgent) && !/iPhone|iPad|Mobile/i.test(navigator.userAgent) && navigator.maxTouchPoints < 2;

async function lerVersaoPublicada(): Promise<VersaoPublicada> {
  const r = await fetch(`/downloads/versao.json?agora=${Date.now()}`, { cache: "no-store" });
  if (!r.ok) throw new Error();
  return (await r.json()) as VersaoPublicada;
}

/** 1 se a for mais nova que b, -1 se mais velha, 0 se igual ("3.0.10" > "3.0.9"). */
export function compararVersoes(a: string, b: string) {
  const pa = a.split(".").map((n) => parseInt(n, 10) || 0);
  const pb = b.split(".").map((n) => parseInt(n, 10) || 0);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    if ((pa[i] ?? 0) !== (pb[i] ?? 0)) return (pa[i] ?? 0) > (pb[i] ?? 0) ? 1 : -1;
  }
  return 0;
}

const dataBr = (iso?: string) => (iso && /^\d{4}-\d{2}-\d{2}$/.test(iso) ? iso.split("-").reverse().join("/") : "");

/** Dentro do aplicativo: versão instalada e verificar se há uma nova. */
function AtualizacaoApp() {
  const atual = window.montzionApp?.versao ?? "";
  const mac = window.montzionApp?.sistema === "mac";
  const [estado, setEstado] = useState<"" | "verificando" | "erro" | "atualizando" | "reiniciando">("");
  const [erroAtualizar, setErroAtualizar] = useState("");
  const podeAtualizarSozinho = temPonte() && compararVersoes(atual || "0", "3.1.61") >= 0;

  async function atualizarAgora() {
    if (!window.confirm("O Montzion vai baixar a versão nova, fechar e abrir de novo (menos de 1 minuto).\n\nSe houver disputa com o robô ligado, espere ela acabar. Atualizar agora?")) return;
    setErroAtualizar("");
    setEstado("atualizando");
    try {
      const r = await ponte.atualizarApp();
      if (!r.ok) throw new Error("Não foi possível atualizar agora.");
      setEstado("reiniciando");
    } catch (e) {
      setEstado("");
      setErroAtualizar(e instanceof Error ? e.message : String(e));
    }
  }
  const [publicada, setPublicada] = useState<VersaoPublicada | null>(null);

  async function verificar() {
    setEstado("verificando");
    try {
      setPublicada(await lerVersaoPublicada());
      setEstado("");
    } catch {
      setEstado("erro");
    }
  }

  const versaoPublicada = publicada ? (mac ? publicada.mac ?? atual : publicada.versao) : "";
  const nova = publicada && atual ? compararVersoes(versaoPublicada, atual) > 0 : false;

  return (
    <section className="cartao app-download">
      <div className="app-download-topo">
        <span className="app-icone">
          <img src="/icones/icone-192.png" alt="" />
        </span>
        <div>
          <h2>Montzion para {mac ? "Mac" : "Windows"}</h2>
          <p className="texto-suave" style={{ margin: "4px 0 0" }}>
            Você está usando o aplicativo. Versão instalada: <strong className="versao-app">{atual || "—"}</strong>
          </p>
        </div>
        <button className="botao secundario" onClick={verificar} disabled={estado === "verificando"}>
          {estado === "verificando" ? <Loader2 className="girando" /> : <RefreshCw />} Verificar atualização
        </button>
      </div>

      {estado === "erro" && <p className="alerta erro">Não foi possível verificar agora. Confira a internet e tente de novo.</p>}

      {publicada && !nova && (
        <p className="aviso-versao ok">
          <CheckCircle2 size={16} /> Você já está na versão mais recente ({atual}).
        </p>
      )}

      {publicada && nova && (
        <div className="aviso-versao nova">
          <div>
            <strong>
              <Sparkles size={16} /> Nova versão {versaoPublicada} disponível
            </strong>
            {publicada.data && <span className="texto-fraco pequeno"> · publicada em {dataBr(publicada.data)}</span>}
            {!!publicada.novidades?.length && (
              <ul>
                {publicada.novidades.map((n) => (
                  <li key={n}>{n}</li>
                ))}
              </ul>
            )}
            <p className="texto-fraco pequeno" style={{ margin: "6px 0 0" }}>
              {podeAtualizarSozinho
                ? "Clique em Atualizar agora: o Montzion baixa a versão nova, confere, troca a antiga e abre de novo sozinho (leva menos de 1 minuto)."
                : mac
                ? "Baixe, arraste o Montzion para a pasta Aplicativos escolhendo Substituir e abra de lá: a versão nova fecha esta janela e abre no lugar. O Mac pede a liberação em Privacidade e Segurança outra vez, como na instalação."
                : "Baixe e abra o instalador: ele fecha esta janela do Montzion, instala a versão nova e abre de novo sozinho, sem perder configurações."}{" "}
              Se houver disputa com o robô ligado, atualize depois que ela acabar.
            </p>
          </div>
          {podeAtualizarSozinho ? (
            <div className="atualizar-app-acoes">
              <button className="botao acento" onClick={atualizarAgora} disabled={estado === "atualizando" || estado === "reiniciando"}>
                {estado === "atualizando" || estado === "reiniciando" ? <Loader2 className="girando" /> : <RefreshCw />}{" "}
                {estado === "atualizando" ? "Baixando a versão nova…" : estado === "reiniciando" ? "Reiniciando o Montzion…" : `Atualizar agora para ${versaoPublicada}`}
              </button>
              <a className="texto-fraco pequeno" href={mac ? `${LINK_MAC_DMG}?v=${versaoPublicada}` : LINK_WINDOWS} download={mac ? "Montzion-Mac.dmg" : "Montzion-Instalador.exe"}>
                ou baixar manualmente
              </a>
            </div>
          ) : (
            <a className="botao acento" href={mac ? `${LINK_MAC_DMG}?v=${versaoPublicada}` : LINK_WINDOWS} download={mac ? "Montzion-Mac.dmg" : "Montzion-Instalador.exe"}>
              <Download /> Baixar versão {versaoPublicada}
            </a>
          )}
        </div>
      )}
      {estado === "reiniciando" && (
        <p className="aviso-versao ok">
          <CheckCircle2 size={16} /> Versão nova instalada. O Montzion vai fechar e abrir de novo em alguns segundos{mac ? "" : " (o instalador termina sozinho)"}.
        </p>
      )}
      {erroAtualizar && <p className="alerta erro">{erroAtualizar}</p>}
    </section>
  );
}

type EventoInstalar = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };

/** Baixar o Montzion para o computador (Windows) ou instalar pelo navegador. */
export function AplicativoConfig() {
  // Dentro do aplicativo não faz sentido oferecer baixar o aplicativo: mostra a versão e a atualização.
  if (noAplicativo()) return <AtualizacaoApp />;
  return <AplicativoNavegador />;
}

function AplicativoNavegador() {
  const [instalavel, setInstalavel] = useState<EventoInstalar | null>(null);
  const [instalado, setInstalado] = useState(() => matchMedia("(display-mode: standalone)").matches);
  const windows = /Windows/i.test(navigator.userAgent);
  const mac = ehMac();
  const computador = noComputador();
  const [versaoMac, setVersaoMac] = useState("");

  useEffect(() => {
    lerVersaoPublicada()
      .then((v) => setVersaoMac(v.mac ?? ""))
      .catch(() => {});
  }, []);

  useEffect(() => {
    const aoPoder = (e: Event) => {
      e.preventDefault();
      setInstalavel(e as EventoInstalar);
    };
    const aoInstalar = () => setInstalado(true);
    addEventListener("beforeinstallprompt", aoPoder);
    addEventListener("appinstalled", aoInstalar);
    return () => {
      removeEventListener("beforeinstallprompt", aoPoder);
      removeEventListener("appinstalled", aoInstalar);
    };
  }, []);

  async function instalarPeloNavegador() {
    if (!instalavel) return;
    await instalavel.prompt();
    await instalavel.userChoice;
    setInstalavel(null);
  }

  const secaoMac = versaoMac ? <BaixarMac versao={versaoMac} /> : null;

  return (
    <>
      <AvisoAberturaFalhou />
      <AvisoAtalhoSite />
      {mac && secaoMac}
      <section className="cartao app-download">
        <div className="app-download-topo">
          <span className="app-icone">
            <img src="/icones/icone-192.png" alt="" />
          </span>
          <div>
            <h2>Montzion para Windows</h2>
            <p className="texto-suave" style={{ margin: "4px 0 0" }}>
              Programa próprio do Montzion: janela com o nome e o ícone do Montzion, sem barra de endereço nem abas, com atalho na
              área de trabalho e no menu Iniciar. É por ele que o robô de lances funciona.
            </p>
          </div>
          <a className="botao acento" href="/downloads/Montzion-Instalador.exe" download="Montzion-Instalador.exe">
            <Download /> Baixar instalador (.exe)
          </a>
        </div>
        {!windows && (
          <p className="texto-amarelo pequeno" style={{ margin: "12px 0 0" }}>
            Este instalador é para Windows.{" "}
            {mac && versaoMac ? "No Mac, use o Montzion para Mac (acima)." : 'Em outro sistema, use a opção "Instalar pelo navegador" abaixo.'}
          </p>
        )}
        <ol className="passos-app">
          <li>
            Clique em <strong>Baixar instalador (.exe)</strong> e abra o arquivo baixado.
          </li>
          <li>
            Se o navegador disser que o arquivo <strong>"não é baixado com frequência"</strong>, clique nos <strong>…</strong> ao lado do
            download → <strong>Manter</strong> → <strong>Mostrar mais</strong> → <strong>Manter mesmo assim</strong>.
          </li>
          <li>
            Se o Windows mostrar <strong>"O Windows protegeu o computador"</strong>, clique em <strong>Mais informações</strong> e
            depois em <strong>Executar assim mesmo</strong>. O aviso aparece porque o instalador é novo e ainda não tem assinatura de
            empresa.
          </li>
          <li>
            Pronto: aparece o atalho <strong>Montzion</strong> na área de trabalho e no menu Iniciar. Não precisa de senha de
            administrador.
          </li>
          <li>
            Já tinha instalado uma versão antiga? Baixe e abra o instalador de novo: ele fecha o Montzion aberto, atualiza e abre
            a versão nova sozinho.
          </li>
          <li>
            Para remover: <strong>Configurações do Windows → Aplicativos → Montzion → Desinstalar</strong>.
          </li>
        </ol>
        <details className="ajuda-defender">
          <summary>
            <ShieldAlert size={15} /> O antivírus do Windows apagou o arquivo ("Ameaças encontradas")?
          </summary>
          <p className="texto-suave pequeno">
            É um alarme falso, comum com programas novos que ainda não têm assinatura digital paga. Para liberar só este arquivo:
          </p>
          <ol className="passos-app">
            <li>
              Abra <strong>Segurança do Windows</strong> (clique no aviso ou procure no menu Iniciar) →{" "}
              <strong>Proteção contra vírus e ameaças</strong> → <strong>Histórico de proteção</strong>.
            </li>
            <li>
              Clique no item do <strong>Montzion-Instalador.exe</strong> → <strong>Ações</strong> → <strong>Permitir no
              dispositivo</strong> (ou <strong>Restaurar</strong>).
            </li>
            <li>Baixe de novo, se o arquivo tiver sumido, e abra normalmente.</li>
          </ol>
          <p className="texto-fraco pequeno">
            Só libere arquivos baixados daqui (montzion.com.br). O instalador não pede senha de administrador e só grava na pasta
            do seu usuário.
          </p>
        </details>
        <p className="texto-fraco pequeno nota-app">
          <ShieldAlert size={14} /> O aplicativo só abre o endereço montzion.com.br: o login e os dados continuam os mesmos da
          plataforma.
        </p>
      </section>

      {!mac && secaoMac}

      {windows && <LinksNoAplicativo />}

      <section className="cartao">
        <h2>
          <MonitorSmartphone size={17} /> {computador ? "Atalho do site (sem o robô)" : "Instalar pelo navegador"}
        </h2>
        <p className="descricao">
          {computador
            ? "No computador, use o aplicativo Montzion acima: é nele que o robô de lances funciona. O atalho do site (instalado pelo Chrome ou Edge) tem o mesmo nome e ícone, mas é só o site — evite instalar os dois para não confundir."
            : "Pelo Chrome, Edge ou Safari: o Montzion vira um ícone na tela, como um aplicativo."}
        </p>
        {computador ? null : instalado ? (
          <p className="texto-verde pequeno">O Montzion já está instalado neste aparelho.</p>
        ) : instalavel ? (
          <button className="botao secundario" onClick={instalarPeloNavegador}>
            <MonitorDown /> Instalar agora
          </button>
        ) : (
          <p className="texto-fraco pequeno" style={{ margin: 0 }}>
            No Chrome ou Edge, clique no ícone de instalar na barra de endereço (ou no menu ⋮ → "Instalar Montzion"). No iPhone,
            use Compartilhar → "Adicionar à Tela de Início".
          </p>
        )}
      </section>
    </>
  );
}

/** Montzion para Mac: .zip com o Montzion.app (abre a plataforma numa janela do Chrome/Edge, com o robô). */
function BaixarMac({ versao }: { versao: string }) {
  return (
    <section className="cartao app-download">
      <div className="app-download-topo">
        <span className="app-icone">
          <img src="/icones/icone-192.png" alt="" />
        </span>
        <div>
          <h2>Montzion para Mac</h2>
          <p className="texto-suave" style={{ margin: "4px 0 0" }}>
            Janela própria do Montzion, com nome e ícone no Dock, o robô de lances e o acompanhamento. Para Macs com chip Apple (M1, M2, M3, M4)
            e com Intel. Versão {versao}.
          </p>
        </div>
        <div className="baixar-mac-botoes">
          <a className="botao acento" href={`${LINK_MAC_DMG}?v=${versao}`} download="Montzion-Mac.dmg">
            <Apple /> Baixar para Mac
          </a>
          <a className="texto-fraco pequeno" href={`${LINK_MAC}?v=${versao}`} download="Montzion-Mac.zip">
            ou baixar em .zip
          </a>
        </div>
      </div>
      <ol className="passos-app">
        <li>
          Na primeira vez que abrir, o Montzion baixa o navegador dele (cerca de 200 MB, só uma vez). Enquanto isso ele abre pelo Google
          Chrome, se houver; da vez seguinte já aparece no Dock com o próprio ícone. Em macOS 12 ou mais antigo, ele continua usando o Chrome.
        </li>
        <li>
          Clique em <strong>Baixar para Mac</strong> e dê dois cliques no <strong>Montzion-Mac.dmg</strong> baixado. Abre uma janela com o
          Montzion e a pasta Aplicativos.
        </li>
        <li>
          <strong>Arraste o Montzion para a pasta Aplicativos</strong> nessa janela (se o Mac perguntar, escolha <strong>Substituir</strong>).
          Depois, pode ejetar o "Montzion" na barra lateral do Finder e apagar o .dmg.
        </li>
        <li>
          Abra o Montzion pela pasta Aplicativos (ou pelo Launchpad). Na primeira vez, o Mac avisa que não pode verificar o aplicativo: clique em{" "}
          <strong>Concluído</strong> (não em "Mover para o Lixo").
        </li>
        <li>
          Abra <strong>Ajustes do Sistema → Privacidade e Segurança</strong>, desça até o fim e clique em <strong>Abrir mesmo assim</strong> ao lado do
          Montzion. Confirme com a senha do Mac (ou Touch ID) e clique em <strong>Abrir mesmo assim</strong> de novo. O aviso aparece porque o
          aplicativo ainda não tem a assinatura paga da Apple (e volta a cada versão nova).
        </li>
        <li>
          Para atualizar: no Montzion, abra <strong>Configurações → Aplicativo</strong> e clique em <strong>Atualizar agora</strong> (versão
          3.1.61 em diante). Ele baixa a versão nova, troca a antiga e abre de novo sozinho, sem pedir a liberação outra vez. Para remover, arraste
          o Montzion da pasta Aplicativos para o Lixo.
        </li>
      </ol>
      <details className="ajuda-defender">
        <summary>
          <ShieldAlert size={15} /> O Montzion não abre ou aparece duas vezes?
        </summary>
        <ol className="passos-app">
          <li>
            Abra o <strong>Monitor de Atividade</strong>, procure "Montzion", selecione cada um e clique no <strong>X</strong> →{" "}
            <strong>Forçar Encerramento</strong> (o "Encerrar" comum não fecha o Montzion).
          </li>
          <li>
            Apague todas as cópias do Montzion (pasta Aplicativos, pasta Transferências e a pasta Aplicativos da sua pasta de usuário, se houver) e
            esvazie o Lixo.
          </li>
          <li>Baixe de novo, arraste para a pasta Aplicativos e abra de lá.</li>
          <li>
            Ainda aparece um Montzion que abre como uma janela do Chrome (com abas ou sem o robô)? É o atalho do site instalado pelo Chrome. No
            Chrome, abra <strong>chrome://apps</strong>, clique com o botão direito no Montzion → <strong>Remover do Chrome</strong>. Da versão
            3.1.60 em diante, o ícone do Montzion fixado no Dock sempre abre o aplicativo com o robô.
          </li>
        </ol>
        <p className="texto-fraco pequeno">
          Da versão 3.1.51 em diante, abrir o Montzion já fecha sozinho uma abertura anterior que tenha ficado presa.
        </p>
      </details>
      <details className="ajuda-defender" open>
        <summary>
          <ShieldAlert size={15} /> O Montzion abre numa aba do navegador (Google Chrome) em vez da janela dele?
        </summary>
        <p className="texto-suave pequeno">
          Abra o Montzion pela pasta Aplicativos. Se abrir de novo numa aba, clique abaixo e mande o diagnóstico para o suporte: ele diz como
          esta janela foi aberta e, se o aplicativo tentou abrir, o que deu errado no Mac (sem senhas, tokens nem CPF/CNPJ). Quando o aplicativo não
          consegue abrir, ele mesmo abre esta página com o diagnóstico e já o copia (versão 3.1.64 em diante).
        </p>
        <BotaoDiagnosticoAbertura />
      </details>
      <p className="texto-fraco pequeno nota-app">
        <ShieldAlert size={14} /> O navegador do Montzion é o navegador oficial do Google para automação, com o nome e o ícone do Montzion e
        separado do seu Chrome de sempre (logins e senhas não se misturam). O aplicativo só abre o endereço montzion.com.br.
      </p>
    </section>
  );
}

/** Neste computador: links compartilhados (ex.: licitação da busca) abrem no aplicativo, no navegador ou perguntam. */
function LinksNoAplicativo() {
  const [escolha, setEscolha] = useState(lerEscolha);
  const opcoes: { valor: "" | "app" | "navegador"; rotulo: string }[] = [
    { valor: "", rotulo: "Perguntar" },
    { valor: "app", rotulo: "No aplicativo" },
    { valor: "navegador", rotulo: "No navegador" },
  ];
  return (
    <section className="cartao">
      <h2>Links compartilhados</h2>
      <p className="descricao">
        Como abrir, neste computador, os links de licitação que a equipe compartilha (WhatsApp, e-mail). "No aplicativo" abre direto no Montzion
        para Windows (versão 3.1.44 ou mais nova).
      </p>
      <div className="segmentado grande">
        {opcoes.map((o) => (
          <button
            key={o.valor || "perguntar"}
            className={escolha === o.valor ? "ativo" : ""}
            onClick={() => {
              guardarEscolha(o.valor);
              setEscolha(o.valor);
            }}
          >
            {o.rotulo}
          </button>
        ))}
      </div>
    </section>
  );
}
