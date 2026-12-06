#!/usr/bin/env sh
set -eu

json_escape() {
  printf '%s' "$1" | awk '
    BEGIN { ORS = "" }
    {
      gsub(/\\/, "\\\\")
      gsub(/"/, "\\\"")
      gsub(/\r/, "\\r")
      gsub(/\t/, "\\t")
      if (NR > 1) printf "\\n"
      printf "%s", $0
    }
  '
}

fail_bootstrap() {
  escaped=$(json_escape "$1")
  printf '{"status":"failed","errors":[{"code":"bootstrap_failed","at":"bootstrap","msg":"%s"}]}\n' "$escaped"
  exit 1
}

emit_ok() {
  ver_escaped=$(json_escape "$1")
  bin_escaped=$(json_escape "$2")
  printf '{"status":"ok","version":"%s","bin":"%s"}\n' "$ver_escaped" "$bin_escaped"
  exit 0
}

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" 2>/dev/null && pwd) || fail_bootstrap "cannot resolve script directory"
SKILL_DIR=$(CDPATH= cd -- "${SCRIPT_DIR}/.." 2>/dev/null && pwd) || fail_bootstrap "cannot resolve skill directory"

VERSION_FILE="${SKILL_DIR}/VERSION"

if [ -n "${FILEBASE_BIN:-}" ]; then
  if [ ! -f "$FILEBASE_BIN" ] || [ ! -x "$FILEBASE_BIN" ]; then
    fail_bootstrap "FILEBASE_BIN is not an executable file: $FILEBASE_BIN"
  fi
  VER="custom"
  if [ -f "$VERSION_FILE" ]; then
    CANDIDATE_VER=$(tr -d '\r\n' < "$VERSION_FILE" 2>/dev/null | sed 's/^[[:space:]]*//;s/[[:space:]]*$//') || CANDIDATE_VER=""
    if [ -n "$CANDIDATE_VER" ]; then
      VER="$CANDIDATE_VER"
    fi
  fi
  emit_ok "$VER" "$FILEBASE_BIN"
fi

if [ ! -f "$VERSION_FILE" ]; then
  fail_bootstrap "missing VERSION file: $VERSION_FILE"
fi
VERSION=$(tr -d '\r\n' < "$VERSION_FILE" 2>/dev/null | sed 's/^[[:space:]]*//;s/[[:space:]]*$//') || fail_bootstrap "failed to read VERSION file"
case "$VERSION" in
  ""|*[[:space:]]*|*/*) fail_bootstrap "invalid VERSION value" ;;
esac

DEFAULT_BASE_CNB="https://cnb.cool/xiong/filebase/-/releases/download"
DEFAULT_BASE_GITHUB="https://github.com/YangtzeCoder/filebase/releases/download"

normalize_base_url() {
  val=$(printf '%s' "$1" | tr -d '\r\n' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')
  while :; do
    case "$val" in
      */) val=${val%/} ;;
      *) break ;;
    esac
  done
  printf '%s' "$val"
}

CUSTOM_BASE=""
if [ -n "${FILEBASE_DOWNLOAD_BASE_URL:-}" ]; then
  CUSTOM_BASE=$(normalize_base_url "$FILEBASE_DOWNLOAD_BASE_URL")
  if [ -z "$CUSTOM_BASE" ]; then
    fail_bootstrap "FILEBASE_DOWNLOAD_BASE_URL is empty"
  fi
fi

UNAME_S=$(uname -s 2>/dev/null || true)
case "$UNAME_S" in
  Darwin)
    OS="darwin"
    BIN_EXT=""
    ;;
  Linux)
    OS="linux"
    BIN_EXT=""
    ;;
  MINGW*|MSYS*|CYGWIN*)
    OS="windows"
    BIN_EXT=".exe"
    ;;
  *)
    fail_bootstrap "unsupported OS: ${UNAME_S:-unknown}"
    ;;
esac

UNAME_M=$(uname -m 2>/dev/null || true)
ARCH=""
if [ "$OS" = "windows" ]; then
  WIN_ARCH="${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-}}"
  case "$WIN_ARCH" in
    ARM64|arm64|aarch64) ARCH="arm64" ;;
    AMD64|amd64|x86_64)  ARCH="amd64" ;;
  esac
fi
if [ -z "$ARCH" ]; then
  case "$UNAME_M" in
    arm64|aarch64) ARCH="arm64" ;;
    x86_64|amd64)  ARCH="amd64" ;;
    *)             fail_bootstrap "unsupported architecture: ${UNAME_M:-unknown}" ;;
  esac
fi

ASSET="filebase-v${VERSION}-${OS}-${ARCH}${BIN_EXT}"

if [ -n "${XDG_CACHE_HOME:-}" ]; then
  CACHE_BASE="$XDG_CACHE_HOME"
elif [ "$OS" = "windows" ] && [ -n "${LOCALAPPDATA:-}" ]; then
  if command -v cygpath >/dev/null 2>&1; then
    CACHE_BASE=$(cygpath -u "$LOCALAPPDATA" 2>/dev/null || printf '%s' "$LOCALAPPDATA" | tr '\\' '/')
  else
    CACHE_BASE=$(printf '%s' "$LOCALAPPDATA" | tr '\\' '/')
  fi
elif [ -n "${HOME:-}" ]; then
  CACHE_BASE="${HOME%/}/.cache"
else
  fail_bootstrap "cannot determine cache directory: XDG_CACHE_HOME and HOME are unset"
fi
CACHE_BASE="${CACHE_BASE%/}"
if [ -z "$CACHE_BASE" ]; then
  fail_bootstrap "invalid cache base directory"
fi

CACHE_DIR="${CACHE_BASE}/filebase/bin/v${VERSION}"
BIN_PATH="${CACHE_DIR}/filebase${BIN_EXT}"

if [ -f "$BIN_PATH" ] && [ -x "$BIN_PATH" ]; then
  emit_ok "$VERSION" "$BIN_PATH"
fi

mkdir -p "$CACHE_DIR" >/dev/null 2>&1 || fail_bootstrap "failed to create cache directory: $CACHE_DIR"

TMP_BIN="${CACHE_DIR}/.filebase.tmp.$$${BIN_EXT}"
TMP_SUMS="${CACHE_DIR}/.checksums.tmp.$$"

cleanup() {
  rm -f "$TMP_BIN" "$TMP_SUMS" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

download_file() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 1 --connect-timeout 5 --max-time 60 -o "$dest" "$url" >/dev/null 2>&1
    return $?
  fi
  if command -v wget >/dev/null 2>&1; then
    wget -q -T 10 -O "$dest" "$url" >/dev/null 2>&1
    return $?
  fi
  return 127
}

if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
  fail_bootstrap "neither curl nor wget is available to download filebase"
fi

if command -v sha256sum >/dev/null 2>&1; then
  SHA_CMD="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  SHA_CMD="shasum"
else
  fail_bootstrap "no SHA-256 verification tool found (need sha256sum or shasum)"
fi

compute_sha256() {
  if [ "$SHA_CMD" = "sha256sum" ]; then
    sha256sum "$1" 2>/dev/null | awk '{print tolower($1)}'
  else
    shasum -a 256 "$1" 2>/dev/null | awk '{print tolower($1)}'
  fi
}

if [ -n "$CUSTOM_BASE" ]; then
  set -- "$CUSTOM_BASE"
else
  set -- "$DEFAULT_BASE_CNB" "$DEFAULT_BASE_GITHUB"
fi

DOWNLOADED=0
ERRORS=""
append_error() {
  if [ -z "$ERRORS" ]; then
    ERRORS="$1"
  else
    ERRORS="${ERRORS}; $1"
  fi
}

for BASE in "$@"; do
  rm -f "$TMP_BIN" "$TMP_SUMS" >/dev/null 2>&1 || true

  SUMS_URL="${BASE}/v${VERSION}/checksums.txt"
  BIN_URL="${BASE}/v${VERSION}/${ASSET}"

  if ! download_file "$SUMS_URL" "$TMP_SUMS"; then
    append_error "${BASE}: failed to download checksums"
    continue
  fi

  EXPECTED_SHA=$(tr -d '\r' < "$TMP_SUMS" | awk -v asset="$ASSET" '
    NF >= 2 {
      hash = $1
      file = $2
      sub(/^\*/, "", file)
      if (file == asset) {
        print tolower(hash)
        exit
      }
    }
  ')
  if ! printf '%s' "$EXPECTED_SHA" | grep -Eq '^[0-9a-f]{64}$'; then
    append_error "${BASE}: checksum entry not found for ${ASSET}"
    continue
  fi

  if ! download_file "$BIN_URL" "$TMP_BIN"; then
    append_error "${BASE}: failed to download binary"
    continue
  fi

  ACTUAL_SHA=$(compute_sha256 "$TMP_BIN" || true)
  if [ -z "$ACTUAL_SHA" ] || [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
    append_error "${BASE}: SHA-256 checksum mismatch for ${ASSET}"
    continue
  fi

  DOWNLOADED=1
  break
done

if [ "$DOWNLOADED" -ne 1 ]; then
  fail_bootstrap "failed to fetch ${ASSET} (${ERRORS})"
fi

chmod +x "$TMP_BIN" >/dev/null 2>&1 || fail_bootstrap "failed to mark downloaded binary executable"
if ! mv -f "$TMP_BIN" "$BIN_PATH" >/dev/null 2>&1; then
  if [ ! -f "$BIN_PATH" ]; then
    fail_bootstrap "failed to install downloaded binary to $BIN_PATH"
  fi
  rm -f "$TMP_BIN" >/dev/null 2>&1 || true
fi
rm -f "$TMP_SUMS" >/dev/null 2>&1 || true
trap - EXIT INT TERM

emit_ok "$VERSION" "$BIN_PATH"
