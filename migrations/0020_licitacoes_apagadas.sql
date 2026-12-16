-- Licitação apagada do quadro: some do quadro e das métricas, mas fica no histórico (quem apagou e quando) e pode
-- ser restaurada. Só o administrador apaga de vez.
ALTER TABLE licitacoes ADD COLUMN apagada_em TEXT;
ALTER TABLE licitacoes ADD COLUMN apagada_por INTEGER REFERENCES usuarios(id) ON DELETE SET NULL;
CREATE INDEX idx_licitacoes_apagada ON licitacoes(apagada_em);

-- Leitura de métricas, relatórios, calendário e avisos: só as licitações que não foram apagadas.
CREATE VIEW licitacoes_ativas AS SELECT * FROM licitacoes WHERE apagada_em IS NULL;
