import { ClipboardCopy, TriangleAlert, X } from "lucide-react";
import { useState } from "react";
import { esquecerDiagnosticoDoApp, lerDiagnosticoDoApp, textoDiagnosticoCompleto } from "../diagnosticoMac";
import { noAplicativo } from "../robo/ponte";
import { avisar } from "./Ui";

async function copiar(texto: string) {
  try {
    await navigator.clipboard.writeText(texto);
    avisar("Diagnóstico copiado. Cole na conversa com o suporte (não tem senhas, chaves nem CPF/CNPJ).");
  } catch {
    // Sem permissão para a área de transferência: mostra o texto para copiar à mão.
    window.prompt("Copie o diagnóstico (Cmd+C) e mande para o suporte:", texto);
  }
}

/** Aviso quando o aplicativo não conseguiu abrir a janela dele e abriu a plataforma no navegador. */
export function AvisoAberturaFalhou() {
  const [diag, setDiag] = useState(() => (noAplicativo() ? null : lerDiagnosticoDoApp()));
  if (!diag || Date.now() - diag.em > 24 * 60 * 60 * 1000) return null;
  const motivo = /Motivo: (.*)/.exec(diag.texto)?.[1] ?? "";
  return (
    <section className="cartao alerta-atalho-site">
      <h2>
        <TriangleAlert size={18} /> O aplicativo Montzion não conseguiu abrir a janela dele
      </h2>
      <p className="texto-suave">
        Por isso a plataforma abriu aqui no navegador, sem o robô de lances.{motivo ? ` Motivo: ${motivo}.` : ""} Copie o diagnóstico e mande para o
        suporte: ele mostra o que aconteceu no Mac (sem senhas, tokens nem CPF/CNPJ). Ele também já foi copiado: é só colar na conversa com o suporte.
      </p>
      <div className="linha-acoes">
        <button className="botao acento" onClick={() => copiar(textoDiagnosticoCompleto())}>
          <ClipboardCopy size={16} /> Copiar diagnóstico
        </button>
        <button
          className="botao secundario"
          onClick={() => {
            esquecerDiagnosticoDoApp();
            setDiag(null);
          }}
        >
          <X size={16} /> Dispensar
        </button>
      </div>
    </section>
  );
}

/** Botão "Copiar diagnóstico" que funciona em qualquer janela (aplicativo, atalho do site ou aba do navegador). */
export function BotaoDiagnosticoAbertura() {
  return (
    <button className="botao secundario" onClick={() => copiar(textoDiagnosticoCompleto())}>
      <ClipboardCopy size={16} /> Copiar diagnóstico da abertura
    </button>
  );
}
