//go:build darwin

// Navegador próprio do Montzion no Mac. O robô precisa controlar o navegador (porta de controle) e o Google não deixa
// fazer isso no Chrome normal da pessoa; por isso o Montzion abria um Chrome separado, que aparecia no Dock como um
// segundo Chrome igual ao dela. Agora o Montzion baixa uma vez o navegador oficial do Google para automação
// ("Chrome for Testing", storage.googleapis.com), troca o nome e o ícone para os do Montzion e o assina de novo
// (assinatura gratuita, no próprio Mac). No Dock ele aparece como "Montzion", com o nosso ícone.
//
// Segurança: o pacote vem do endereço oficial do Google por HTTPS; antes de usar, o Montzion abre o navegador
// escondido, carrega uma página e confere que funciona. Qualquer falha (sem internet, macOS antigo, assinatura) e o
// Montzion segue com o Chrome/Edge instalado, como antes. Fica em ~/Library/Application Support/Montzion/
// NavegadorApp.noindex (".noindex": o Spotlight não lista, para não aparecer um segundo Montzion na busca).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Versão do navegador. Subir junto com as versões do Montzion de tempos em tempos (correções de segurança do Chrome):
// a versão nova é baixada por trás e a antiga é apagada depois.
const versaoNavegadorProprio = "159.0.8154.107"

const nomeExecutavelCfT = "Google Chrome for Testing"

func pastaNavegadorProprio() string {
	return filepath.Join(pastaInstalacao(), "NavegadorApp.noindex")
}

func appNavegadorProprio(versao string) string {
	return filepath.Join(pastaNavegadorProprio(), versao, "Montzion Navegador.app")
}

// navegadorProprio: o executável do navegador do Montzion pronto e testado ("" se ainda não há). Prefere a versão
// atual; se só houver uma anterior pronta, usa ela enquanto a nova é baixada.
func navegadorProprio() string {
	pronto := func(versao string) string {
		app := appNavegadorProprio(versao)
		if !existe(filepath.Join(filepath.Dir(app), "pronto")) {
			return ""
		}
		exe := filepath.Join(app, "Contents", "MacOS", nomeExecutavelCfT)
		if !existe(exe) {
			return ""
		}
		return exe
	}
	if exe := pronto(versaoNavegadorProprio); exe != "" {
		return exe
	}
	itens, _ := os.ReadDir(pastaNavegadorProprio())
	for i := len(itens) - 1; i >= 0; i-- {
		if itens[i].IsDir() {
			if exe := pronto(itens[i].Name()); exe != "" {
				return exe
			}
		}
	}
	return ""
}

// precisaPrepararNavegador: falta a versão atual e não houve falha recente (não tenta de novo a cada abertura).
func precisaPrepararNavegador() bool {
	dir := filepath.Dir(appNavegadorProprio(versaoNavegadorProprio))
	if existe(filepath.Join(dir, "pronto")) {
		return false
	}
	if st, err := os.Stat(filepath.Join(dir, "falhou")); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		return false
	}
	// macOS antigo: o navegador pede macOS 13 ou mais novo.
	if maior, _ := versaoMacOS(); maior > 0 && maior < 13 {
		return false
	}
	return true
}

func versaoMacOS() (int, error) {
	saida, err := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	if err != nil {
		return 0, err
	}
	maior, _, _ := strings.Cut(strings.TrimSpace(string(saida)), ".")
	return strconv.Atoi(maior)
}

// prepararNavegadorProprio baixa, ajusta, assina e testa o navegador. Um por vez (trava em arquivo).
func prepararNavegadorProprio() error {
	dir := filepath.Dir(appNavegadorProprio(versaoNavegadorProprio))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	trava := filepath.Join(dir, "preparando")
	if dados, err := os.ReadFile(trava); err == nil {
		// Outro processo preparando (e vivo): não começa de novo. Trava de um processo que morreu: ignora.
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(dados))); pid > 1 && pid != os.Getpid() && syscall.Kill(pid, 0) == nil {
			if st, err := os.Stat(trava); err == nil && time.Since(st.ModTime()) < 40*time.Minute {
				return errors.New("já está sendo preparado")
			}
		}
	}
	_ = os.WriteFile(trava, []byte(strconv.Itoa(os.Getpid())), 0o644)
	defer os.Remove(trava)
	err := prepararNavegadorProprioJa(dir)
	if err != nil {
		registrarLog("navegador próprio: %v (seguindo com o Chrome instalado)", err)
		_ = os.WriteFile(filepath.Join(dir, "falhou"), []byte(err.Error()), 0o644)
		return err
	}
	_ = os.Remove(filepath.Join(dir, "falhou"))
	_ = os.WriteFile(filepath.Join(dir, "pronto"), []byte(time.Now().Format(time.RFC3339)), 0o644)
	registrarLog("navegador próprio pronto (%s)", versaoNavegadorProprio)
	apagarNavegadoresAntigos()
	return nil
}

func prepararNavegadorProprioJa(dir string) error {
	arq := "mac-x64"
	if runtime.GOARCH == "arm64" {
		arq = "mac-arm64"
	}
	endereco := fmt.Sprintf("https://storage.googleapis.com/chrome-for-testing-public/%s/%s/chrome-%s.zip", versaoNavegadorProprio, arq, arq)
	registrarLog("navegador próprio: baixando %s", endereco)
	zip := filepath.Join(dir, "baixando.zip")
	defer os.Remove(zip)
	if err := baixarArquivoGrande(endereco, zip); err != nil {
		return fmt.Errorf("download: %w", err)
	}
	extraido := filepath.Join(dir, "extraindo")
	_ = os.RemoveAll(extraido)
	defer os.RemoveAll(extraido)
	// ditto: o descompactador do próprio Mac (mantém os atalhos internos do pacote e as permissões).
	if saida, err := exec.Command("/usr/bin/ditto", "-x", "-k", zip, extraido).CombinedOutput(); err != nil {
		return fmt.Errorf("descompactar: %v %s", err, strings.TrimSpace(string(saida)))
	}
	origem := filepath.Join(extraido, "chrome-"+arq, nomeExecutavelCfT+".app")
	if !existe(origem) {
		return errors.New("o pacote do navegador veio diferente do esperado")
	}
	if err := rebatizarNavegador(origem); err != nil {
		return fmt.Errorf("nome e ícone: %w", err)
	}
	// Assinatura gratuita (ad-hoc) do pacote inteiro, depois de trocar nome e ícone. Os atributos (quarentena do
	// download) saem antes: depois, apagariam a assinatura do abridor (um script guarda a assinatura neles).
	_ = exec.Command("/usr/bin/xattr", "-cr", origem).Run()
	if saida, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", origem).CombinedOutput(); err != nil {
		return fmt.Errorf("assinar: %v %s", err, strings.TrimSpace(string(saida)))
	}
	destino := appNavegadorProprio(versaoNavegadorProprio)
	_ = os.RemoveAll(destino)
	if err := os.Rename(origem, destino); err != nil {
		return fmt.Errorf("mover: %w", err)
	}
	if err := testarNavegador(filepath.Join(destino, "Contents", "MacOS", nomeExecutavelCfT)); err != nil {
		_ = os.RemoveAll(destino)
		return fmt.Errorf("teste: %w", err)
	}
	return nil
}

// rebatizarNavegador: nome "Montzion" e o ícone do Montzion (o Dock e a barra de menus mostram estes).
func rebatizarNavegador(app string) error {
	info := filepath.Join(app, "Contents", "Info.plist")
	for _, args := range [][]string{
		{"-replace", "CFBundleName", "-string", "Montzion"},
		{"-replace", "CFBundleDisplayName", "-string", "Montzion"},
	} {
		if saida, err := exec.Command("/usr/bin/plutil", append(args, info)...).CombinedOutput(); err != nil {
			return fmt.Errorf("%v %s", err, strings.TrimSpace(string(saida)))
		}
	}
	// Sem o ícone do catálogo (Assets.car), o Mac usa o app.icns, que é trocado pelo do Montzion.
	_ = exec.Command("/usr/bin/plutil", "-remove", "CFBundleIconName", info).Run()
	if dados := iconeMontzion(); dados != nil {
		_ = os.WriteFile(filepath.Join(app, "Contents", "Resources", "app.icns"), dados, 0o644)
	}
	// Os nomes traduzidos ("Google Chrome for Testing" em cada idioma) passam por cima do Info.plist: saem.
	lprojs, _ := filepath.Glob(filepath.Join(app, "Contents", "Resources", "*.lproj", "InfoPlist.strings"))
	for _, l := range lprojs {
		_ = os.Remove(l)
	}
	return instalarAbridor(app)
}

// Abridor do navegador: o ícone do navegador no Dock (fixado com "Manter no Dock") abria o navegador sozinho, sem o
// Montzion: uma janela comum, com abas e barra de endereço, sem o robô (parecia "a versão do Google"). Agora o
// programa principal do pacote é este script: aberto pelo Dock/Finder (sem argumentos), ele abre o Montzion, que
// liga o navegador do jeito certo; com argumentos (o Montzion abrindo), segue direto para o navegador.
const nomeAbridor = "montzion-abrir"

const scriptAbridor = `#!/bin/sh
# Montzion: o navegador aberto pelo Dock ou pelo Finder abre o aplicativo Montzion (janela própria, com o robô).
if [ "$#" -eq 0 ] || [ "${1#-psn_}" != "$1" ]; then
  /usr/bin/open -b br.com.montzion.app && exit 0
fi
exec "$(dirname "$0")/` + nomeExecutavelCfT + `" "$@"
`

func instalarAbridor(app string) error {
	if err := os.WriteFile(filepath.Join(app, "Contents", "MacOS", nomeAbridor), []byte(scriptAbridor), 0o755); err != nil {
		return err
	}
	info := filepath.Join(app, "Contents", "Info.plist")
	if saida, err := exec.Command("/usr/bin/plutil", "-replace", "CFBundleExecutable", "-string", nomeAbridor, info).CombinedOutput(); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(string(saida)))
	}
	return nil
}

func executavelDoPacote(app string) string {
	saida, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleExecutable", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(saida))
}

// iconeMontzion: o ícone do Montzion.app que está rodando (nil se não achar).
func iconeMontzion() []byte {
	eu, err := os.Executable()
	if err != nil {
		return nil
	}
	dados, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(eu)), "Resources", "montzion.icns"))
	if err != nil {
		return nil
	}
	return dados
}

// ajustarNavegadorPronto: o navegador preparado por uma versão anterior do Montzion recebe o que mudou depois: o
// ícone atual e o abridor (ícone do Dock abre o Montzion). Assina de novo e testa; se algo falhar, volta como estava.
func ajustarNavegadorPronto(app string) {
	icone := filepath.Join(app, "Contents", "Resources", "app.icns")
	novo := iconeMontzion()
	antigo, _ := os.ReadFile(icone)
	trocarIcone := novo != nil && antigo != nil && string(antigo) != string(novo)
	execAntes := executavelDoPacote(app)
	faltaAbridor := execAntes != "" && execAntes != nomeAbridor
	if !trocarIcone && !faltaAbridor {
		return
	}
	voltar := func() {
		if trocarIcone {
			_ = os.WriteFile(icone, antigo, 0o644)
		}
		if faltaAbridor {
			_ = exec.Command("/usr/bin/plutil", "-replace", "CFBundleExecutable", "-string", execAntes, filepath.Join(app, "Contents", "Info.plist")).Run()
			_ = os.Remove(filepath.Join(app, "Contents", "MacOS", nomeAbridor))
		}
		_ = exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).Run()
	}
	if trocarIcone {
		if os.WriteFile(icone, novo, 0o644) != nil {
			return
		}
	}
	if faltaAbridor {
		if err := instalarAbridor(app); err != nil {
			registrarLog("navegador próprio: abridor não instalado (%v)", err)
			voltar()
			return
		}
	}
	_ = exec.Command("/usr/bin/xattr", "-cr", app).Run()
	if saida, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		registrarLog("navegador próprio: ajuste não assinou (%v %s); voltando como estava", err, strings.TrimSpace(string(saida)))
		voltar()
		return
	}
	if err := testarNavegador(filepath.Join(app, "Contents", "MacOS", nomeExecutavelCfT)); err != nil {
		registrarLog("navegador próprio: depois do ajuste o teste falhou (%v); voltando como estava", err)
		voltar()
		return
	}
	now := time.Now()
	_ = os.Chtimes(app, now, now) // o Dock relê o ícone
	registrarLog("navegador próprio ajustado (ícone: %v, abridor do Dock: %v)", trocarIcone, faltaAbridor)
}

// encerrarNavegadorSolto fecha o navegador do Montzion aberto sem o Montzion (ex.: pelo ícone fixado no Dock, antes
// do abridor): uma janela comum do navegador, com abas, sem o robô. Só processos deste navegador sem o perfil do
// Montzion; o Chrome da pessoa não é tocado.
func encerrarNavegadorSolto(exe, perfil string) {
	saida, err := exec.Command("/bin/ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return
	}
	var pids []int
	for _, linha := range strings.Split(string(saida), "\n") {
		linha = strings.TrimSpace(linha)
		pidTxt, cmd, ok := strings.Cut(linha, " ")
		if !ok {
			continue
		}
		cmd = strings.TrimSpace(cmd)
		if !strings.HasPrefix(cmd, exe) || strings.Contains(cmd, "--user-data-dir="+perfil) || strings.Contains(cmd, "--headless") {
			continue
		}
		if pid, err := strconv.Atoi(pidTxt); err == nil && pid != os.Getpid() {
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		return
	}
	registrarLog("navegador do Montzion aberto sem o Montzion (janela comum, sem o robô); fechando")
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		vivo := false
		for _, pid := range pids {
			if syscall.Kill(pid, 0) == nil {
				vivo = true
			}
		}
		if !vivo {
			return
		}
	}
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// apagarAtalhosDoNavegador: atalhos do site instalados DENTRO do navegador do Montzion ("Abrir no app" / "Instalar
// Montzion" nessa janela comum) viram um segundo "Montzion" na pasta de aplicativos do usuário, sem o robô. São só
// do navegador do Montzion (Chrome for Testing): os do Chrome da pessoa não são tocados.
func apagarAtalhosDoNavegador() {
	casa, err := os.UserHomeDir()
	if err != nil {
		return
	}
	pastas, _ := filepath.Glob(filepath.Join(casa, "Applications", "Chrome for Testing Apps*"))
	for _, pasta := range pastas {
		apps, _ := filepath.Glob(filepath.Join(pasta, "*.app"))
		for _, app := range apps {
			saida, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
			if err != nil || !strings.Contains(strings.ToLower(string(saida)), "for.testing.app.") {
				continue
			}
			if strings.Contains(strings.ToLower(filepath.Base(app)), "montzion") {
				if os.RemoveAll(app) == nil {
					registrarLog("atalho do site no navegador do Montzion apagado: %s", filepath.Base(app))
				}
			}
		}
	}
}

// testarNavegador abre o navegador escondido com um perfil temporário, carrega uma página e confere que ela roda.
func testarNavegador(exe string) error {
	perfil, err := os.MkdirTemp("", "montzion-teste-navegador")
	if err != nil {
		return err
	}
	defer os.RemoveAll(perfil)
	porta := portaLivre()
	ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelar()
	cmd := exec.CommandContext(ctx, exe, "--headless=new", fmt.Sprintf("--remote-debugging-port=%d", porta), "--user-data-dir="+perfil,
		"--no-first-run", "--no-default-browser-check", "data:text/html,<title>ok</title><script>document.title='montzion-'+(6*7)</script>")
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	limite := time.Now().Add(40 * time.Second)
	for time.Now().Before(limite) {
		r, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", porta))
		if err == nil {
			var lista []struct {
				Title string `json:"title"`
			}
			_ = json.NewDecoder(r.Body).Decode(&lista)
			r.Body.Close()
			for _, t := range lista {
				if t.Title == "montzion-42" {
					return nil // a página carregou e o JavaScript rodou
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("o navegador abriu, mas a página de teste não rodou")
}

// baixarArquivoGrande baixa para um arquivo (~200 MB), com tempo generoso e registro do andamento.
func baixarArquivoGrande(endereco, destino string) error {
	cliente := &http.Client{Timeout: 30 * time.Minute, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 20 * time.Second}).DialContext}}
	r, err := cliente.Get(endereco)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("o servidor respondeu %d", r.StatusCode)
	}
	f, err := os.Create(destino + ".parcial")
	if err != nil {
		return err
	}
	n, err := io.Copy(f, r.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(destino + ".parcial")
		return err
	}
	if r.ContentLength > 0 && n != r.ContentLength {
		os.Remove(destino + ".parcial")
		return fmt.Errorf("download incompleto (%d de %d bytes)", n, r.ContentLength)
	}
	registrarLog("navegador próprio: baixados %.0f MB", float64(n)/1e6)
	return os.Rename(destino+".parcial", destino)
}

// apagarNavegadoresAntigos apaga as versões anteriores (a atual ficou pronta).
func apagarNavegadoresAntigos() {
	itens, _ := os.ReadDir(pastaNavegadorProprio())
	for _, it := range itens {
		if it.IsDir() && it.Name() != versaoNavegadorProprio {
			_ = os.RemoveAll(filepath.Join(pastaNavegadorProprio(), it.Name()))
		}
	}
}

// avisoMac mostra uma notificação discreta do Mac (canto da tela).
func avisoMac(texto string) {
	script := fmt.Sprintf(`display notification %q with title "Montzion"`, texto)
	_ = exec.Command("/usr/bin/osascript", "-e", script).Start()
}
