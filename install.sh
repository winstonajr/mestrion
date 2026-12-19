#!/bin/sh
# Instalador do Mestrion para Linux, macOS e WSL.
#
# Uso:
#   curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
#
# Opções (também aceitas via variáveis de ambiente):
#   -v, --version <tag>   Versão para instalar (padrão: última release)
#                         variável: MESTRION_VERSION
#   -d, --dir <dir>       Diretório de instalação (padrão: ~/.local/bin, ou
#                         /usr/local/bin quando executado como root)
#                         variável: MESTRION_INSTALL_DIR
#   -h, --help            Mostra esta ajuda
#
# Exemplos:
#   curl -fsSL .../install.sh | sh -s -- --version v0.1.0
#   MESTRION_INSTALL_DIR="$HOME/bin" curl -fsSL .../install.sh | sh

set -eu

REPO="${MESTRION_REPO:-winstonajr/mestrion}"
VERSION="${MESTRION_VERSION:-}"
INSTALL_DIR="${MESTRION_INSTALL_DIR:-}"

say() {
	printf '%s\n' "$*"
}

die() {
	printf 'mestrion install: erro: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
Instalador do Mestrion (Linux, macOS e WSL)

Uso:
  curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
  curl -fsSL .../install.sh | sh -s -- [opções]

Opções:
  -v, --version <tag>   Versão para instalar (padrão: última release; ex.: v0.1.0)
  -d, --dir <dir>       Diretório de instalação (padrão: ~/.local/bin; root: /usr/local/bin)
  -h, --help            Mostra esta ajuda

Variáveis de ambiente:
  MESTRION_VERSION      Equivale a --version
  MESTRION_INSTALL_DIR  Equivale a --dir
  MESTRION_REPO         Repositório GitHub (padrão: winstonajr/mestrion)
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
	-v | --version)
		[ $# -ge 2 ] || die "faltou o valor de $1"
		VERSION="$2"
		shift 2
		;;
	--version=*)
		VERSION="${1#*=}"
		shift
		;;
	-d | --dir)
		[ $# -ge 2 ] || die "faltou o valor de $1"
		INSTALL_DIR="$2"
		shift 2
		;;
	--dir=*)
		INSTALL_DIR="${1#*=}"
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "opção desconhecida: $1 (use --help)"
		;;
	esac
done

# Dependências básicas.
command -v curl >/dev/null 2>&1 || die "curl não encontrado"
command -v tar >/dev/null 2>&1 || die "tar não encontrado"

# Sistema operacional e arquitetura.
os="$(uname -s)"
case "$os" in
Linux) os="linux" ;;
Darwin) os="darwin" ;;
MINGW* | MSYS* | CYGWIN*)
	die "este instalador cobre Linux, macOS e WSL; no Windows nativo baixe o .zip em https://github.com/${REPO}/releases"
	;;
*) die "sistema operacional não suportado: $os" ;;
esac

machine="$(uname -m)"
case "$machine" in
x86_64 | amd64) arch="amd64" ;;
aarch64 | arm64) arch="arm64" ;;
*) die "arquitetura não suportada: $machine (disponíveis: amd64, arm64)" ;;
esac

# Resolve a versão: usa a informada ou descobre a última release pelo redirect
# de /releases/latest (evita o limite de requisições da API do GitHub).
if [ -z "$VERSION" ]; then
	latest_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")" ||
		die "não foi possível consultar a última release em https://github.com/${REPO}/releases"
	VERSION="${latest_url##*/}"
	case "$VERSION" in
	v[0-9]*) ;;
	*) die "não foi possível determinar a última versão (resposta: $latest_url)" ;;
	esac
fi

case "$VERSION" in
v*) tag="$VERSION" ;;
*) tag="v$VERSION" ;;
esac
version="${tag#v}"
case "$version" in
[0-9]*.[0-9]*.[0-9]*) ;;
*) die "versão inválida: $VERSION (use o formato vX.Y.Z)" ;;
esac

asset="mestrion_${version}_${os}_${arch}.tar.gz"
checksums="mestrion_${version}_checksums.txt"
base_url="https://github.com/${REPO}/releases/download/${tag}"

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t mestrion.XXXXXX)" || die "não foi possível criar diretório temporário"
trap 'rm -rf "$tmp"' EXIT INT TERM HUP

say "Baixando mestrion ${version} (${os}/${arch})..."
curl -fsSL --retry 3 --retry-delay 1 -o "${tmp}/${asset}" "${base_url}/${asset}" ||
	die "falha ao baixar ${base_url}/${asset}"
curl -fsSL --retry 3 --retry-delay 1 -o "${tmp}/${checksums}" "${base_url}/${checksums}" ||
	die "falha ao baixar ${base_url}/${checksums}"

# Confere o SHA-256 do arquivo antes de extrair.
expected="$(awk -v f="$asset" '$2 == f { print $1; exit }' "${tmp}/${checksums}")"
[ -n "$expected" ] || die "checksum de ${asset} não encontrado em ${checksums}"

if command -v sha256sum >/dev/null 2>&1; then
	actual="$(sha256sum "${tmp}/${asset}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
	actual="$(shasum -a 256 "${tmp}/${asset}" | awk '{ print $1 }')"
elif command -v openssl >/dev/null 2>&1; then
	actual="$(openssl dgst -sha256 "${tmp}/${asset}" | awk '{ print $NF }')"
else
	die "nenhum utilitário para SHA-256 encontrado (instale sha256sum, shasum ou openssl)"
fi

[ "$actual" = "$expected" ] || die "checksum inválido para ${asset} (esperado ${expected}, obtido ${actual})"
say "Checksum SHA-256 verificado."

tar -xzf "${tmp}/${asset}" -C "$tmp" || die "falha ao extrair ${asset}"
bin="${tmp}/mestrion/mestrion"
[ -f "$bin" ] || die "binário mestrion não encontrado dentro de ${asset}"

# Diretório de instalação.
if [ -z "$INSTALL_DIR" ]; then
	if [ "$(id -u)" -eq 0 ]; then
		INSTALL_DIR="/usr/local/bin"
	else
		INSTALL_DIR="${HOME}/.local/bin"
	fi
fi

mkdir -p "$INSTALL_DIR" 2>/dev/null ||
	die "não foi possível criar ${INSTALL_DIR} (use --dir ou MESTRION_INSTALL_DIR para outro diretório)"
dest="${INSTALL_DIR}/mestrion"

if [ -w "$INSTALL_DIR" ]; then
	if command -v install >/dev/null 2>&1; then
		install -m 755 "$bin" "$dest" || die "falha ao instalar em ${dest}"
	else
		cp "$bin" "$dest" && chmod 755 "$dest" || die "falha ao instalar em ${dest}"
	fi
else
	die "sem permissão de escrita em ${INSTALL_DIR} (use --dir ou MESTRION_INSTALL_DIR para outro diretório)"
fi

say "mestrion ${version} instalado em ${dest}"
alias_dest="${INSTALL_DIR}/msn"
if command -v msn >/dev/null 2>&1 || [ -e "$alias_dest" ] || [ -L "$alias_dest" ]; then
	say "Aviso: msn já existe no PATH ou em ${INSTALL_DIR}; alias curto ignorado."
else
	ln -s "mestrion" "$alias_dest" || die "falha ao criar alias em ${alias_dest}"
	say "Alias curto msn instalado em ${alias_dest}"
fi
case ":${PATH}:" in
*":${INSTALL_DIR}:"*) ;;
*)
	say ""
	say "Atenção: ${INSTALL_DIR} não está no seu PATH. Adicione ao seu shell:"
	say "  export PATH=\"${INSTALL_DIR}:\$PATH\""
	;;
esac
