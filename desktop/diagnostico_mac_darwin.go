//go:build darwin

package main

// Diagnóstico da abertura no Mac: quando o Montzion não consegue abrir a janela dele e cai no navegador padrão (a
// "aba do Google"), ele junta o que dá para saber sem a pessoa fazer nada — versão do macOS, onde o Montzion está,
// outras cópias e atalhos com o mesmo nome, o estado do navegador do Montzion e o fim do registro — sem senhas,
// tokens nem números de documentos. O texto vai para a área de transferência e para a página que abre (no endereço,
// depois do "#", que não sai do computador), onde há o botão "Copiar diagnóstico". (Não grava na Mesa: o macOS
// pediria permissão para a pasta.)

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func saidaComando(nome string, args ...string) string {
	saida, err := exec.Command(nome, args...).Output()
	if err != nil {
		return "—"
	}
	return strings.TrimSpace(string(saida))
}

func ultimasLinhas(arquivo string, n int) string {
	dados, err := os.ReadFile(arquivo)
	if err != nil {
		return "(sem arquivo)"
	}
	linhas := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(dados)), "\r\n", "\n"), "\n")
	if len(linhas) > n {
		linhas = linhas[len(linhas)-n:]
	}
	return strings.Join(linhas, "\n")
}

// appsChamadosMontzion: todos os "Montzion" que o Mac pode abrir (o aplicativo, cópias e atalhos de site).
func appsChamadosMontzion() []string {
	home, _ := os.UserHomeDir()
	var achados []string
	// (Sem olhar Transferências e Mesa: o macOS pediria permissão para essas pastas.)
	padroes := []string{
		"/Applications/*ontzion*.app",
		filepath.Join(home, "Applications", "*ontzion*.app"),
		filepath.Join(home, "Applications", "*", "*ontzion*.app"), // "Chrome Apps.localized", "Chrome for Testing Apps"
	}
	for _, p := range padroes {
		lista, _ := filepath.Glob(p)
		for _, a := range lista {
			id := saidaComando("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(a, "Contents", "Info.plist"))
			achados = append(achados, fmt.Sprintf("%s (id %s, versão %s)", a, id, valorOuTraco(versaoDoApp(a))))
		}
	}
	return achados
}

func diagnosticoMac(motivo string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Montzion %s — diagnóstico da abertura no Mac (%s)\n\n", versao, time.Now().Format("02/01 15:04:05"))
	fmt.Fprintf(&b, "Motivo: %s\n", motivo)
	fmt.Fprintf(&b, "macOS: %s (%s) · processador: %s\n", saidaComando("/usr/bin/sw_vers", "-productVersion"), runtime.GOARCH, saidaComando("/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string"))
	eu, _ := os.Executable()
	fmt.Fprintf(&b, "Este Montzion: %s\n", eu)
	fmt.Fprintf(&b, "Navegador do Montzion: %s\n", valorOuTraco(navegadorProprio()))
	if itens, err := os.ReadDir(pastaNavegadorProprio()); err == nil {
		for _, it := range itens {
			dir := filepath.Join(pastaNavegadorProprio(), it.Name())
			marcas := []string{}
			for _, m := range []string{"pronto", "falhou", "preparando"} {
				if dados, err := os.ReadFile(filepath.Join(dir, m)); err == nil {
					marcas = append(marcas, m+"="+strings.TrimSpace(string(dados)))
				}
			}
			fmt.Fprintf(&b, "  versão %s: %s (programa principal: %s)\n", it.Name(), strings.Join(marcas, "; "), valorOuTraco(executavelDoPacote(filepath.Join(dir, "Montzion Navegador.app"))))
		}
	}
	fmt.Fprintf(&b, "Chrome/Edge instalado: %s\n", valorOuTraco(procurarNavegadorMac()))
	fmt.Fprintf(&b, "Aplicativos chamados Montzion no Mac:\n")
	for _, a := range appsChamadosMontzion() {
		fmt.Fprintf(&b, "  %s\n", a)
	}
	fmt.Fprintf(&b, "Processos abertos agora:\n")
	for _, l := range strings.Split(saidaComando("/bin/ps", "-axo", "pid=,comm="), "\n") {
		if strings.Contains(strings.ToLower(l), "montzion") || strings.Contains(l, "Chrome for Testing") || strings.Contains(l, "Google Chrome") && !strings.Contains(l, "Helper") {
			fmt.Fprintf(&b, "  %s\n", strings.TrimSpace(l))
		}
	}
	fmt.Fprintf(&b, "\n== Erros da janela do Mac (queda) ==\n%s\n", ultimasLinhas(filepath.Join(pastaInstalacao(), "erros-mac.log"), 60))
	fmt.Fprintf(&b, "\n== Erros do navegador ==\n%s\n", ultimasLinhas(filepath.Join(pastaInstalacao(), "navegador-erros.log"), 12))
	fmt.Fprintf(&b, "\n== Registro ==\n%s\n", ultimasLinhas(filepath.Join(pastaInstalacao(), "montzion.log"), 70))
	t := b.String()
	home, _ := os.UserHomeDir()
	if home != "" {
		t = strings.ReplaceAll(t, home, "~") // sem o nome da pessoa no Mac
	}
	t = jwtNoTexto.ReplaceAllString(t, "[token]")
	t = chaveNoTexto.ReplaceAllString(t, "$1$2[oculto]")
	return mascararNumeros(t)
}

// falhaAoAbrir: o Montzion não abriu a janela dele. Registra, guarda o diagnóstico (área de transferência e
// diagnostico-abertura.txt na pasta do Montzion) e abre a plataforma no navegador com o diagnóstico na página, para a pessoa copiar e mandar ao suporte.
func falhaAoAbrir(motivo, caminho string) {
	registrarLog("abertura falhou: %s", motivo)
	diag := diagnosticoMac(motivo)
	_ = os.WriteFile(filepath.Join(pastaInstalacao(), "diagnostico-abertura.txt"), []byte(diag), 0o644)
	copiar := exec.Command("/usr/bin/pbcopy")
	copiar.Stdin = strings.NewReader(diag)
	_ = copiar.Run()
	// O diagnóstico vai depois do "#": o navegador não manda essa parte para o site; só a página no computador lê.
	curto := diag
	if len(curto) > 12000 {
		curto = curto[:12000]
	}
	if caminho == "" {
		caminho = "/configuracoes/aplicativo"
	}
	abrirNoNavegador(endereco + caminho + "#mzdiag=" + base64.RawURLEncoding.EncodeToString([]byte(curto)))
}
