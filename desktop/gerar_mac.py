#!/usr/bin/env python3
"""Monta o Montzion.app para Mac (só biblioteca padrão do Python).

Uso: gerar_mac.py <binario-arm64> <binario-amd64> <icone.ico> <icone-512.png> <versao> <pasta-saida>

- junta os dois binários num só (universal: Macs com chip Apple e com Intel), como o lipo do Mac faz;
- gera o ícone .icns a partir das imagens PNG do .ico e do ícone de 512 px;
- escreve o Info.plist (aplicativo comum: ícone no Dock e menus; a janela é do próprio Mac, com o WebKit).
"""
import os
import plistlib
import shutil
import struct
import sys

CPU_X86_64 = 0x01000007
CPU_ARM64 = 0x0100000C
ALINHAMENTO = 14  # 2^14 = 16 KiB (página do Mac com chip Apple)


def cpu_do_macho(dados: bytes):
    magico = struct.unpack("<I", dados[:4])[0]
    if magico != 0xFEEDFACF:
        raise SystemExit("não é um executável Mach-O de 64 bits")
    cputype, cpusubtype = struct.unpack("<ii", dados[4:12])
    return cputype & 0xFFFFFFFF, cpusubtype & 0xFFFFFFFF


def universal(binarios, saida):
    """Formato "fat" do Mac: cabeçalho big-endian + cada arquitetura alinhada em 16 KiB."""
    passo = 1 << ALINHAMENTO
    fatias, offset = [], passo  # o cabeçalho cabe com folga antes da primeira fatia
    for caminho in binarios:
        with open(caminho, "rb") as f:
            dados = f.read()
        fatias.append((cpu_do_macho(dados), offset, dados))
        offset = ((offset + len(dados) + passo - 1) // passo) * passo
    with open(saida, "wb") as f:
        f.write(struct.pack(">II", 0xCAFEBABE, len(fatias)))
        for (cpu, sub), off, dados in fatias:
            f.write(struct.pack(">IIIII", cpu, sub, off, len(dados), ALINHAMENTO))
        for _, off, dados in fatias:
            f.seek(off)
            f.write(dados)
    os.chmod(saida, 0o755)


def pngs_do_ico(caminho):
    with open(caminho, "rb") as f:
        d = f.read()
    _, _, n = struct.unpack("<HHH", d[:6])
    imagens = {}
    for i in range(n):
        w, h, _, _, _, _, tam, off = struct.unpack("<BBBBHHII", d[6 + 16 * i : 22 + 16 * i])
        png = d[off : off + tam]
        if png[:4] == b"\x89PNG":
            imagens[w or 256] = png
    return imagens


def icns(ico, png512, saida):
    # Ícone no estilo do Mac (quadrado branco arredondado com o logo), como os outros aplicativos do Dock: em
    # recursos/mac-icone/<tamanho>.png. Sem ele, o logo redondo do .ico.
    pasta_mac = os.path.join(os.path.dirname(os.path.abspath(ico)), "mac-icone")
    imgs = {}
    if os.path.isdir(pasta_mac):
        for nome in os.listdir(pasta_mac):
            if nome.endswith(".png"):
                with open(os.path.join(pasta_mac, nome), "rb") as f:
                    imgs[int(nome[:-4])] = f.read()
    else:
        imgs = pngs_do_ico(ico)
        with open(png512, "rb") as f:
            imgs[512] = f.read()
    # tipo do .icns -> tamanho da imagem PNG
    tipos = [("icp4", 16), ("icp5", 32), ("ic11", 32), ("icp6", 64), ("ic12", 64), ("ic07", 128), ("ic08", 256), ("ic13", 256), ("ic09", 512), ("ic14", 512), ("ic10", 1024)]
    blocos = b""
    for tipo, tam in tipos:
        if tam in imgs:
            blocos += tipo.encode() + struct.pack(">I", 8 + len(imgs[tam])) + imgs[tam]
    with open(saida, "wb") as f:
        f.write(b"icns" + struct.pack(">I", 8 + len(blocos)) + blocos)


def main():
    if len(sys.argv) != 7:
        raise SystemExit(__doc__)
    arm64, amd64, ico, png512, versao, pasta = sys.argv[1:]
    app = os.path.join(pasta, "Montzion.app")
    shutil.rmtree(app, ignore_errors=True)
    os.makedirs(os.path.join(app, "Contents", "MacOS"))
    os.makedirs(os.path.join(app, "Contents", "Resources"))
    universal([arm64, amd64], os.path.join(app, "Contents", "MacOS", "montzion"))
    icns(ico, png512, os.path.join(app, "Contents", "Resources", "montzion.icns"))
    info = {
        "CFBundleDevelopmentRegion": "pt-BR",
        "CFBundleDisplayName": "Montzion",
        "CFBundleExecutable": "montzion",
        "CFBundleIconFile": "montzion",
        "CFBundleIdentifier": "br.com.montzion.app",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundleName": "Montzion",
        "CFBundlePackageType": "APPL",
        "CFBundleShortVersionString": versao,
        "CFBundleVersion": versao,
        "LSApplicationCategoryType": "public.app-category.business",
        "LSMinimumSystemVersion": "11.0",
        "NSPrincipalClass": "NSApplication",
        "NSHighResolutionCapable": True,
        "NSHumanReadableCopyright": "Montzion - gestão de licitações",
        "CFBundleURLTypes": [{"CFBundleURLName": "Montzion", "CFBundleURLSchemes": ["montzion"]}],
        # As páginas (gov.br, Compras.gov.br) abrem como no Safari: sem isso o macOS aplica aos sites dentro do
        # aplicativo a regra de segurança dos aplicativos (ATS) e recusa sites do governo com criptografia mais antiga
        # ("A TLS error caused the secure connection to fail"). Vale só para o conteúdo das páginas.
        "NSAppTransportSecurity": {"NSAllowsArbitraryLoadsInWebContent": True},
    }
    with open(os.path.join(app, "Contents", "Info.plist"), "wb") as f:
        plistlib.dump(info, f)
    with open(os.path.join(app, "Contents", "PkgInfo"), "w") as f:
        f.write("APPL????")
    print(app)


if __name__ == "__main__":
    main()
