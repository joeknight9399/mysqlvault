#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-v1.0.0}"
SEMVER="${VERSION#v}"
DIST_DIR="dist/${VERSION}"
LDFLAGS="-s -w -X main.version=${VERSION}"

rm -rf "${DIST_DIR}"
mkdir -p "${DIST_DIR}"

echo "==> Running race-detector unit tests..."
go test -race ./...

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
  "windows/amd64"
)

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [ "${GOOS}" = "windows" ]; then
    EXT=".exe"
  fi

  OUT_NAME="mysqlvault-${VERSION}-${GOOS}-${GOARCH}${EXT}"
  echo "==> Building CLI: ${OUT_NAME}"
  CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" \
    go build -trimpath -ldflags="${LDFLAGS}" -o "${DIST_DIR}/${OUT_NAME}" ./cmd/mysqlvault
done

# Build Ubuntu/Debian .deb package (also builds frontend + desktop GUI binary)
./scripts/package-deb.sh "${SEMVER}"

ARCH="$(dpkg --print-architecture)"
cp "build/bin/mysqlvault-desktop" "${DIST_DIR}/mysqlvault-desktop-${VERSION}-linux-${ARCH}"
cp "dist/mysqlvault_${SEMVER}_${ARCH}.deb" "${DIST_DIR}/"

if [ -f "docs/CLI_MANUAL.md" ]; then
  cp "docs/CLI_MANUAL.md" "${DIST_DIR}/CLI_MANUAL.md"
fi

echo "==> Generating SHA-256 checksums..."
(cd "${DIST_DIR}" && sha256sum mysqlvault* CLI_MANUAL.md 2>/dev/null || sha256sum mysqlvault* > SHA256SUMS.txt)
(cd "${DIST_DIR}" && sha256sum mysqlvault* > SHA256SUMS.txt)

echo "==> Release bundle ready in ${DIST_DIR}:"
ls -lh "${DIST_DIR}"