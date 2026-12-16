//go:build !darwin && !windows

package main

// instalarAtualizacao (Linux, só testes): baixou e conferiu; não troca nada.
func instalarAtualizacao(arquivo, nova string) error {
	registrarLog("atualização: (teste) versão %s baixada em %s", nova, arquivo)
	return nil
}
