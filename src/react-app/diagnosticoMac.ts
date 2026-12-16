// Diagnóstico da abertura do aplicativo no Mac. Quando o Montzion não consegue abrir a janela dele, ele abre a
// plataforma no navegador com o diagnóstico depois do "#" (#mzdiag=...): essa parte do endereço não sai do
// computador. A página guarda o texto aqui (só neste navegador), tira do endereço e mostra o botão de copiar.

import { noAplicativo } from "./robo/ponte";

const CHAVE = "montzion:diagnostico-abertura";

export interface DiagnosticoApp {
  texto: string;
  em: number;
}

/** Chamado ao abrir a página: guarda o diagnóstico que veio do aplicativo (se veio) e limpa o endereço. */
export function capturarDiagnosticoDoApp() {
  try {
    const m = /[#&]mzdiag=([\w-]+)/.exec(location.hash);
    if (!m) return;
    const b64 = m[1].replace(/-/g, "+").replace(/_/g, "/");
    const bytes = Uint8Array.from(atob(b64 + "===".slice((b64.length + 3) % 4)), (c) => c.charCodeAt(0));
    const texto = new TextDecoder().decode(bytes);
    localStorage.setItem(CHAVE, JSON.stringify({ texto, em: Date.now() } satisfies DiagnosticoApp));
    history.replaceState(history.state, "", location.pathname + location.search);
  } catch {
    // diagnóstico ilegível: segue sem ele
  }
}

export function lerDiagnosticoDoApp(): DiagnosticoApp | null {
  try {
    const v = JSON.parse(localStorage.getItem(CHAVE) ?? "null") as DiagnosticoApp | null;
    return v && typeof v.texto === "string" ? v : null;
  } catch {
    return null;
  }
}

export function esquecerDiagnosticoDoApp() {
  try {
    localStorage.removeItem(CHAVE);
  } catch {
    /* nada */
  }
}

/** O que esta janela é: o aplicativo, o atalho do site ou uma aba comum do navegador (e qual navegador). */
export function diagnosticoDestaJanela() {
  const mm = (q: string) => (typeof matchMedia === "function" ? matchMedia(q).matches : false);
  const modo = mm("(display-mode: standalone)") ? "atalho do site / janela de aplicativo (standalone)" : mm("(display-mode: minimal-ui)") ? "minimal-ui" : "aba comum do navegador";
  const app = window.montzionApp;
  return [
    `Esta janela: ${app ? `aplicativo Montzion ${app.versao} (${app.sistema ?? "windows"})` : "NÃO é o aplicativo Montzion"}`,
    `Modo da janela: ${modo}`,
    `Robô ligado na página: ${typeof window.montzionRobo === "function" ? "sim" : "não"}`,
    `Navegador: ${navigator.userAgent}`,
    `Marcas do navegador: ${((navigator as Navigator & { userAgentData?: { brands?: { brand: string; version: string }[] } }).userAgentData?.brands ?? []).map((b) => `${b.brand} ${b.version}`).join(", ") || "—"}`,
    `Veio de: ${document.referrer ? new URL(document.referrer).host : "(abertura direta)"}`,
    `Página: ${location.pathname}`,
    `Hora: ${new Date().toLocaleString("pt-BR")}`,
  ].join("\n");
}

/** Texto completo para o suporte: esta janela + o que o aplicativo mandou (se mandou). */
export function textoDiagnosticoCompleto() {
  const app = lerDiagnosticoDoApp();
  const partes = [`Montzion — diagnóstico da plataforma no ${/Mac/i.test(navigator.userAgent) ? "Mac" : "computador"}`, "", diagnosticoDestaJanela()];
  if (app) partes.push("", `== Diagnóstico enviado pelo aplicativo (${new Date(app.em).toLocaleString("pt-BR")}) ==`, app.texto);
  else if (!noAplicativo()) partes.push("", "O aplicativo Montzion não mandou diagnóstico para esta janela: ela não foi aberta pelo aplicativo (foi aberta pelo navegador, por um favorito ou por um atalho do site).");
  return partes.join("\n");
}
