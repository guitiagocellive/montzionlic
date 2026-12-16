import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import "@fontsource-variable/geist";
import "./estilos.css";
import { recarregarParaVersaoNova } from "./versaoNova";
import { capturarDiagnosticoDoApp } from "./diagnosticoMac";

// O aplicativo do Mac não abriu a janela dele e abriu a plataforma aqui com o diagnóstico no endereço (#mzdiag=).
capturarDiagnosticoDoApp();

// Versão nova do site publicada com a página aberta: um arquivo da página antiga sumiu. Recarrega e pega a nova.
window.addEventListener("vite:preloadError", (e) => {
  if (recarregarParaVersaoNova()) e.preventDefault();
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
