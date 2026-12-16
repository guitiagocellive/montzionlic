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
	// Assinatura gratuita (ad-hoc) do pacote inteiro, depois de trocar nome e ícone.
	if saida, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", origem).CombinedOutput(); err != nil {
		return fmt.Errorf("assinar: %v %s", err, strings.TrimSpace(string(saida)))
	}
	_ = exec.Command("/usr/bin/xattr", "-cr", origem).Run()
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
	return nil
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

// atualizarIconeNavegador: o navegador já preparado por uma versão anterior fica com o ícone daquela versão. Quando o
// ícone do Montzion muda (ex.: 3.1.59, no estilo dos aplicativos do Mac), troca no navegador e assina de novo. Se a
// assinatura falhar, volta o ícone anterior (o navegador continua como estava).
func atualizarIconeNavegador(app string) {
	novo := iconeMontzion()
	destino := filepath.Join(app, "Contents", "Resources", "app.icns")
	antigo, err := os.ReadFile(destino)
	if novo == nil || err != nil || string(antigo) == string(novo) {
		return
	}
	if os.WriteFile(destino, novo, 0o644) != nil {
		return
	}
	if saida, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		registrarLog("navegador próprio: ícone novo não assinou (%v %s); mantendo o anterior", err, strings.TrimSpace(string(saida)))
		_ = os.WriteFile(destino, antigo, 0o644)
		_ = exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).Run()
		return
	}
	now := time.Now()
	_ = os.Chtimes(app, now, now) // o Dock relê o ícone
	registrarLog("navegador próprio: ícone atualizado")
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
