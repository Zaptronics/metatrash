#!/bin/bash
# Installs Pandoc and Typst for exporting notes as Word, PDF and HTML (Core 0.143.0,
# internal/service/export_note.go, docs/export.md). Run as root on the Metatrash server.
#
#   sudo bash deploy/pandoc/install.sh            # installs, prints the global.export block
#   sudo bash deploy/pandoc/install.sh --check    # only checks what is installed
#
# Both are single programs from their GitHub releases, pinned by version and SHA-256 (checked
# 2026-12-16), copied to /usr/local/bin like DuckDB (so SELinux labels them as programs), with
# their licences in /usr/local/share/doc/metatrash-export. Nothing else on the system changes.
set -euo pipefail

PANDOC_VERSION=3.14
TYPST_VERSION=0.15.1
case "$(uname -m)" in
  aarch64|arm64)
    PANDOC_FILE=pandoc-$PANDOC_VERSION-linux-arm64.tar.gz
    PANDOC_SHA=c692f3d78a415741bbbac4cdbbbe26fa7edca1f43d2301b982fbf4009cc8cf7f
    TYPST_NAME=typst-aarch64-unknown-linux-musl
    TYPST_SHA=5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee
    ;;
  x86_64|amd64)
    PANDOC_FILE=pandoc-$PANDOC_VERSION-linux-amd64.tar.gz
    PANDOC_SHA=c5f4720cdefb3f7bdc5d07202ef579feef0d1370773c873804dd8fdaa8c4f1b8
    TYPST_NAME=typst-x86_64-unknown-linux-musl
    TYPST_SHA=a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c
    ;;
  *) echo "Unsupported machine $(uname -m)" >&2; exit 1 ;;
esac
DOCS=/usr/local/share/doc/metatrash-export

check() {
  local ok=0
  if /usr/local/bin/pandoc --version 2>/dev/null | head -1 | grep -q "^pandoc $PANDOC_VERSION\$"; then
    echo "OK   pandoc $PANDOC_VERSION at /usr/local/bin/pandoc"
  else
    echo "FAIL pandoc $PANDOC_VERSION not at /usr/local/bin/pandoc"; ok=1
  fi
  if /usr/local/bin/typst --version 2>/dev/null | grep -q "^typst $TYPST_VERSION "; then
    echo "OK   typst $TYPST_VERSION at /usr/local/bin/typst"
  else
    echo "FAIL typst $TYPST_VERSION not at /usr/local/bin/typst"; ok=1
  fi
  return $ok
}

if [ "${1:-}" = "--check" ]; then check; exit $?; fi
if [ "$(id -u)" != 0 ]; then echo "Run as root (sudo)." >&2; exit 1; fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
curl -fsSL --retry 3 -o "$PANDOC_FILE" "https://github.com/jgm/pandoc/releases/download/$PANDOC_VERSION/$PANDOC_FILE"
curl -fsSL --retry 3 -o "$TYPST_NAME.tar.xz" "https://github.com/typst/typst/releases/download/v$TYPST_VERSION/$TYPST_NAME.tar.xz"
echo "$PANDOC_SHA  $PANDOC_FILE" | sha256sum -c -
echo "$TYPST_SHA  $TYPST_NAME.tar.xz" | sha256sum -c -

tar -xzf "$PANDOC_FILE" -C "$work" --no-same-owner
tar -xJf "$TYPST_NAME.tar.xz" -C "$work" --no-same-owner
install -m 0755 "$work/pandoc-$PANDOC_VERSION/bin/pandoc" /usr/local/bin/pandoc
install -m 0755 "$work/$TYPST_NAME/typst" /usr/local/bin/typst
install -d -m 0755 "$DOCS"
install -m 0644 "$work/$TYPST_NAME/LICENSE" "$DOCS/typst-LICENSE"
echo "Pandoc $PANDOC_VERSION (GPL-2.0-or-later): https://github.com/jgm/pandoc, run as a separate program." > "$DOCS/pandoc-LICENSE"
if command -v restorecon >/dev/null 2>&1; then restorecon /usr/local/bin/pandoc /usr/local/bin/typst || true; fi

check
cat <<'BLOCK'

Add this to "global" in the spaces configuration (then restart Metatrash):

  "export": {"enabled": true, "pandoc": "/usr/local/bin/pandoc", "typst": "/usr/local/bin/typst", "tempDir": "/var/lib/metatrash/export-tmp"}

and make the temp folder, owned by the service user:

  install -d -m 0700 -o metatrash -g metatrash /var/lib/metatrash/export-tmp
BLOCK
