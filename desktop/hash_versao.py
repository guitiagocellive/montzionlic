#!/usr/bin/env python3
"""Grava o SHA-256 de um download em public/downloads/versao.json (o botão "Atualizar" do aplicativo confere).

Uso: hash_versao.py <campo> <arquivo>   (ex.: macSha256 ../public/downloads/Montzion-Mac.zip)
"""
import hashlib
import json
import os
import sys

campo, arquivo = sys.argv[1:3]
h = hashlib.sha256()
with open(arquivo, "rb") as f:
    for bloco in iter(lambda: f.read(1 << 20), b""):
        h.update(bloco)
caminho = os.path.join(os.path.dirname(os.path.abspath(arquivo)), "versao.json")
with open(caminho, encoding="utf-8") as f:
    dados = json.load(f)
dados[campo] = h.hexdigest()
with open(caminho, "w", encoding="utf-8") as f:
    f.write(json.dumps(dados, ensure_ascii=False, indent=2) + "\n")
print(f"{campo} = {dados[campo]}")
