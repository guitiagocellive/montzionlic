-- Última busca de licitações de cada pessoa (filtros), para a tela de busca já abrir buscando — também no aplicativo
-- e em outro computador, que não têm os filtros salvos no navegador.
ALTER TABLE usuarios ADD COLUMN busca_licitacoes TEXT;
