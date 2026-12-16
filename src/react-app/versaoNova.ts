// Depois de publicar uma versão nova do site, uma janela que ficou aberta (principalmente a do aplicativo, que fica
// aberta o dia todo) ainda tem a página antiga, que aponta para arquivos que não existem mais
// ("Failed to fetch dynamically imported module: .../assets/ModalAssinar-xxxx.js"). Nesse caso a página se
// recarrega sozinha, uma vez, e já abre a versão nova — em vez de mostrar "Algo deu errado nesta tela".

const CHAVE = "montzion:recarregou-versao";

/** O erro é de arquivo da página que sumiu (versão nova publicada)? */
export function ehErroDeVersaoNova(erro: unknown) {
  const msg = erro instanceof Error ? `${erro.name} ${erro.message}` : String(erro ?? "");
  return /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS|ChunkLoadError|Loading chunk \S+ failed/i.test(msg);
}

/** Recarrega a página para pegar a versão nova. Devolve false se já recarregou há pouco (evita recarregar sem parar). */
export function recarregarParaVersaoNova(): boolean {
  try {
    const antes = Number(sessionStorage.getItem(CHAVE) ?? 0);
    if (Date.now() - antes < 30_000) return false;
    sessionStorage.setItem(CHAVE, String(Date.now()));
  } catch {
    // sem sessionStorage: recarrega mesmo assim (no máximo uma vez por erro)
  }
  location.reload();
  return true;
}
