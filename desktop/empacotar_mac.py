#!/usr/bin/env python3
"""Compacta o Montzion.app num .zip que o Mac abre com dois cliques (mantém as permissões de execução).

Uso: empacotar_mac.py <Montzion.app> <saida.zip>
"""
import os
import sys
import zipfile

DATA = (2026, 1, 1, 0, 0, 0)


def main():
    if len(sys.argv) != 3:
        raise SystemExit(__doc__)
    app, saida = sys.argv[1:]
    raiz = os.path.dirname(os.path.abspath(app))
    tmp = saida + ".novo"
    with zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as z:
        for pasta, dirs, arquivos in os.walk(os.path.abspath(app)):
            dirs.sort()
            rel = os.path.relpath(pasta, raiz)
            info = zipfile.ZipInfo(rel + "/", date_time=DATA)
            info.create_system = 3  # Unix: o Mac lê as permissões abaixo
            info.external_attr = (0o40755 << 16) | 0x10
            z.writestr(info, b"")
            for nome in sorted(arquivos):
                caminho = os.path.join(pasta, nome)
                info = zipfile.ZipInfo(os.path.join(rel, nome), date_time=DATA)
                info.create_system = 3
                info.external_attr = (0o100755 if os.access(caminho, os.X_OK) else 0o100644) << 16
                info.compress_type = zipfile.ZIP_DEFLATED
                with open(caminho, "rb") as f:
                    z.writestr(info, f.read())
    os.replace(tmp, saida)


if __name__ == "__main__":
    main()
