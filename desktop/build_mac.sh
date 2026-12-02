#!/usr/bin/env bash
# Gera o Montzion para Mac em public/downloads/Montzion-Mac.zip (Montzion.app universal: chip Apple e Intel).
# Requer: Go 1.22+, Python 3 (só biblioteca padrão) e o rcodesign (apple-codesign, de código aberto) para a
# assinatura "ad-hoc": gratuita, sem conta da Apple. O Mac com chip Apple só roda programas assinados, e a assinatura
# do pacote inteiro (Info.plist e ícone) evita o aviso de "aplicativo danificado". Sem a conta paga de desenvolvedor,
# o Mac ainda pede, na primeira vez, para liberar em Ajustes do Sistema → Privacidade e Segurança → "Abrir mesmo assim".
set -euo pipefail
cd "$(dirname "$0")"

VERSAO=$(sed -n 's/^[[:space:]]*versao[[:space:]]*=[[:space:]]*"\(.*\)".*/\1/p' comum.go)
RCODESIGN=${RCODESIGN:-$(command -v rcodesign || true)}
if [ -z "$RCODESIGN" ]; then
  echo "rcodesign não encontrado (instale o apple-codesign ou defina RCODESIGN=/caminho/rcodesign)" >&2
  exit 1
fi
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
for ARCH in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$ARCH go build -trimpath -o "$TMP/montzion-$ARCH" .
done
python3 gerar_mac.py "$TMP/montzion-arm64" "$TMP/montzion-amd64" recursos/montzion.ico ../public/icones/icone-512.png "$VERSAO" "$TMP"
"$RCODESIGN" sign "$TMP/Montzion.app" >/dev/null
# Confere a assinatura (o "rcodesign verify" acusa erro falso em assinatura ad-hoc): as duas arquiteturas assinadas,
# com o Info.plist e os recursos do pacote amarrados.
INFO=$("$RCODESIGN" print-signature-info "$TMP/Montzion.app/Contents/MacOS/montzion")
for MARCA in "CodeSignatureFlags(ADHOC)" "identifier: br.com.montzion.app" "Info (1)" "Resources (3)"; do
  [ "$(grep -cF "$MARCA" <<<"$INFO")" -ge 2 ] || { echo "assinatura sem: $MARCA" >&2; exit 1; }
done
[ -f "$TMP/Montzion.app/Contents/_CodeSignature/CodeResources" ] || { echo "pacote sem CodeResources" >&2; exit 1; }
mkdir -p ../public/downloads
python3 empacotar_mac.py "$TMP/Montzion.app" ../public/downloads/Montzion-Mac.zip
ls -la ../public/downloads/Montzion-Mac.zip
