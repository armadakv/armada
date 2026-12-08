#!/bin/sh
# Install the Armada CLIs from a GitHub release.
#
#   curl -sSfL https://raw.githubusercontent.com/armadakv/armada/master/install.sh | sh
#   curl -sSfL https://raw.githubusercontent.com/armadakv/armada/master/install.sh | sh -s -- -b ~/.local/bin -v v0.5.1 arq
#
# Installs arq and arctl by default; name the tools to install a subset or add the armada server.
# Downloads prebuilt binaries for Linux and macOS on amd64 and arm64. On other platforms (e.g. Windows
# under Git Bash, MSYS2 or Cygwin, or other architectures) it falls back to building with go install.

set -eu

REPO="armadakv/armada"
BINDIR="${BINDIR:-/usr/local/bin}"
VERSION="${VERSION:-latest}"
FROM_SOURCE="${FROM_SOURCE:-}"
DEFAULT_TOOLS="arq arctl"
MODULE="github.com/${REPO}"

usage() {
	cat <<EOF
Install the Armada CLIs from a GitHub release of ${REPO}.

Usage: install.sh [-b BINDIR] [-v VERSION] [-s] [TOOL...]

  -b BINDIR   install directory (default: ${BINDIR}; also \$BINDIR)
  -v VERSION  release tag, e.g. v0.5.1 (default: the latest release; also \$VERSION)
  -s          build from source with go install instead of downloading a prebuilt binary
  -h          show this help

TOOL is arq, arctl, or armada (the server); the default is: ${DEFAULT_TOOLS}.

Prebuilt binaries exist for Linux and macOS on amd64 and arm64. Elsewhere (e.g. Windows under Git Bash,
MSYS2 or Cygwin) the script builds the tools with go install, which needs Go on the PATH.
EOF
}

log() { printf '%s\n' "$*" >&2; }
fail() {
	log "install.sh: $*"
	exit 1
}

has() { command -v "$1" >/dev/null 2>&1; }

# http_get URL prints the body of URL.
http_get() {
	if has curl; then
		curl -fsSL "$1"
	elif has wget; then
		wget -qO- "$1"
	else
		fail "curl or wget is required"
	fi
}

# http_download URL FILE saves URL to FILE and fails quietly (status 1) when the download fails.
http_download() {
	if has curl; then
		curl -fsSL -o "$2" "$1"
	else
		wget -qO "$2" "$1"
	fi
}

sha256() {
	if has sha256sum; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif has shasum; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	elif has openssl; then
		openssl dgst -sha256 "$1" | sed 's/^.*= //'
	else
		return 1
	fi
}

detect_os() {
	case "$(uname -s)" in
	Linux) echo linux ;;
	Darwin) echo darwin ;;
	MINGW* | MSYS* | CYGWIN*) echo windows ;;
	*) uname -s | tr '[:upper:]' '[:lower:]' ;;
	esac
}

detect_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) uname -m ;;
	esac
}

# has_prebuilt OS ARCH reports whether releases ship a binary for the platform.
has_prebuilt() {
	case "$1/$2" in
	linux/amd64 | linux/arm64 | darwin/amd64 | darwin/arm64) return 0 ;;
	*) return 1 ;;
	esac
}

# go_install OS TOOLS... builds the tools with go install and installs them into BINDIR.
go_install() {
	os="$1"
	shift
	has go || fail "Go is required to build from source (https://go.dev/dl/), or download a release from https://github.com/${REPO}/releases"
	gobin="${tmp}/gobin"
	mkdir -p "${gobin}"
	ext=""
	[ "${os}" = "windows" ] && ext=".exe"
	for tool in "$@"; do
		log "Building ${tool} ${VERSION} with go install (this can take a few minutes)"
		GOBIN="${gobin}" go install -ldflags "-X ${MODULE}/version.Version=${VERSION}" "${MODULE}/cmd/${tool}@${VERSION}" ||
			fail "go install ${MODULE}/cmd/${tool}@${VERSION} failed"
		install_file "${gobin}/${tool}${ext}" "${BINDIR}/${tool}${ext}"
		log "Installed ${tool} ${VERSION} to ${BINDIR}/${tool}${ext}"
	done
}

latest_version() {
	tag=$(http_get "https://api.github.com/repos/${REPO}/releases/latest" |
		sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
	[ -n "${tag}" ] || fail "could not determine the latest release of ${REPO}; pass -v VERSION"
	echo "${tag}"
}

# install_file SRC DEST installs SRC as an executable DEST, with sudo when BINDIR is not writable.
install_file() {
	if [ -w "${BINDIR}" ]; then
		install -m 0755 "$1" "$2"
	elif has sudo; then
		log "${BINDIR} is not writable; using sudo"
		sudo install -m 0755 "$1" "$2"
	else
		fail "${BINDIR} is not writable; pass -b with a writable directory, e.g. -b \"\$HOME/.local/bin\""
	fi
}

main() {
	while getopts "b:v:sh" opt; do
		case "${opt}" in
		b) BINDIR="${OPTARG}" ;;
		v) VERSION="${OPTARG}" ;;
		s) FROM_SOURCE=1 ;;
		h)
			usage
			exit 0
			;;
		*)
			usage >&2
			exit 2
			;;
		esac
	done
	shift $((OPTIND - 1))

	tools="${*:-${DEFAULT_TOOLS}}"
	for tool in ${tools}; do
		case "${tool}" in
		arq | arctl | armada) ;;
		*) fail "unknown tool ${tool}; choose from arq, arctl, armada" ;;
		esac
	done

	os=$(detect_os)
	arch=$(detect_arch)
	if [ "${VERSION}" = "latest" ]; then
		VERSION=$(latest_version)
	fi
	case "${VERSION}" in
	v*) ;;
	*) VERSION="v${VERSION}" ;;
	esac

	tmp=$(mktemp -d)
	trap 'rm -rf "${tmp}"' EXIT
	if [ ! -d "${BINDIR}" ]; then
		mkdir -p "${BINDIR}" 2>/dev/null || { has sudo && sudo mkdir -p "${BINDIR}"; } ||
			fail "could not create ${BINDIR}"
	fi

	if [ -n "${FROM_SOURCE}" ] || ! has_prebuilt "${os}" "${arch}"; then
		if [ -z "${FROM_SOURCE}" ]; then
			log "Warning: no prebuilt binaries for ${os}/${arch}; falling back to building from source with go install"
		fi
		# shellcheck disable=SC2086 # tools is a space-separated list of known names
		go_install "${os}" ${tools}
		check_path
		return
	fi

	asset="armada-${os}-${arch}.tar.gz"
	base="https://github.com/${REPO}/releases/download/${VERSION}"
	log "Downloading ${asset} from ${REPO} ${VERSION}"
	http_download "${base}/${asset}" "${tmp}/${asset}" ||
		fail "could not download ${base}/${asset}; check that release ${VERSION} exists"

	if http_download "${base}/checksums.txt" "${tmp}/checksums.txt" 2>/dev/null; then
		expected=$(grep " ${asset}\$" "${tmp}/checksums.txt" | cut -d ' ' -f 1)
		[ -n "${expected}" ] || fail "checksums.txt of ${VERSION} has no entry for ${asset}"
		actual=$(sha256 "${tmp}/${asset}") || fail "sha256sum, shasum or openssl is required to verify the download"
		[ "${expected}" = "${actual}" ] || fail "checksum mismatch for ${asset}: expected ${expected}, got ${actual}"
		log "Verified the SHA-256 checksum"
	else
		log "Release ${VERSION} has no checksums.txt; skipping checksum verification"
	fi

	tar -xzf "${tmp}/${asset}" -C "${tmp}"
	for tool in ${tools}; do
		[ -f "${tmp}/${tool}" ] || fail "${asset} does not contain ${tool}"
		install_file "${tmp}/${tool}" "${BINDIR}/${tool}"
		log "Installed ${tool} ${VERSION} to ${BINDIR}/${tool}"
	done

	# The linux/amd64 binaries are built with cgo and need glibc.
	if [ "${os}/${arch}" = "linux/amd64" ] && ls /lib/ld-musl-* >/dev/null 2>&1; then
		log "Warning: this system uses musl; the linux/amd64 binaries need glibc (on Alpine: apk add gcompat)"
	fi
	check_path
}

check_path() {
	case ":${PATH}:" in
	*":${BINDIR}:"*) ;;
	*) log "Note: ${BINDIR} is not in your PATH" ;;
	esac
}

main "$@"
