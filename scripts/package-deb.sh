#!/usr/bin/env bash
set -euo pipefail

RAW_VERSION="${1:-1.0.0}"
VERSION="${RAW_VERSION#v}"
ARCH="$(dpkg --print-architecture)"
PKG_NAME="mysqlvault"
STAGE_DIR="build/deb/${PKG_NAME}_${VERSION}_${ARCH}"
OUT_DEB="dist/${PKG_NAME}_${VERSION}_${ARCH}.deb"
LDFLAGS="-s -w -X main.version=v${VERSION}"

echo "==> Packaging ${PKG_NAME} ${VERSION} (${ARCH})..."

# Ensure app icons exist
if [ ! -f "build/appicon.png" ] || [ ! -f "cmd/mysqlvault-desktop/appicon.png" ]; then
  if [ -f "scripts/gen_icon.go" ]; then
    echo "==> Generating appicon.png..."
    go run scripts/gen_icon.go
  else
    echo "Error: build/appicon.png not found. Run scripts/gen_icon.go first." >&2
    exit 1
  fi
fi

# Build stripped CLI binary
echo "==> Building CLI binary..."
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -ldflags="${LDFLAGS}" -o bin/mysqlvault ./cmd/mysqlvault

# Build frontend & stripped Wails desktop binary
echo "==> Building Desktop GUI binary..."
(cd frontend && npm install && npm run build)
mkdir -p build/bin
go build -trimpath -tags "desktop,production,webkit2_41" \
  -ldflags="${LDFLAGS}" \
  -o build/bin/mysqlvault-desktop \
  ./cmd/mysqlvault-desktop

# Prepare clean staging tree
rm -rf "${STAGE_DIR}"
mkdir -p \
  "${STAGE_DIR}/DEBIAN" \
  "${STAGE_DIR}/usr/bin" \
  "${STAGE_DIR}/usr/share/applications" \
  "${STAGE_DIR}/usr/share/icons/hicolor/1024x1024/apps" \
  "${STAGE_DIR}/usr/share/pixmaps" \
  "${STAGE_DIR}/usr/lib/systemd/user"

# Install binaries
install -m 0755 bin/mysqlvault "${STAGE_DIR}/usr/bin/mysqlvault"
install -m 0755 build/bin/mysqlvault-desktop "${STAGE_DIR}/usr/bin/mysqlvault-desktop"

# Install icons (hicolor + pixmaps fallback for desktop environments)
install -m 0644 build/appicon.png "${STAGE_DIR}/usr/share/icons/hicolor/1024x1024/apps/mysqlvault.png"
install -m 0644 build/appicon.png "${STAGE_DIR}/usr/share/pixmaps/mysqlvault.png"

# Install FreeDesktop application entry
cat > "${STAGE_DIR}/usr/share/applications/mysqlvault.desktop" <<'EOF'
[Desktop Entry]
Name=MySQLVault
GenericName=MySQL Backup & Recovery
Comment=Encrypted MySQL Backup, Verification & Recovery Utility
Exec=/usr/bin/mysqlvault-desktop
Icon=mysqlvault
Terminal=false
Type=Application
Categories=Development;Database;System;
Keywords=mysql;backup;restore;database;vault;encryption;
StartupWMClass=mysqlvault-desktop
EOF
chmod 0644 "${STAGE_DIR}/usr/share/applications/mysqlvault.desktop"

# Install systemd user service for unattended scheduled backups
cat > "${STAGE_DIR}/usr/lib/systemd/user/mysqlvault.service" <<'EOF'
[Unit]
Description=MySQLVault Automated Backup Scheduler Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/bin/mysqlvault daemon
Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
EOF
chmod 0644 "${STAGE_DIR}/usr/lib/systemd/user/mysqlvault.service"

# Calculate Installed-Size in KiB
INSTALLED_SIZE=$(du -sk "${STAGE_DIR}/usr" | cut -f1)

# Write DEBIAN/control
cat > "${STAGE_DIR}/DEBIAN/control" <<EOF
Package: ${PKG_NAME}
Version: ${VERSION}
Section: database
Priority: optional
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_SIZE}
Depends: libc6, libgtk-3-0, libwebkit2gtk-4.1-0
Maintainer: MySQLVault Maintainers <maintainers@mysqlvault.local>
Homepage: https://github.com/mysqlvault/mysqlvault
Description: Reliable, portable MySQL backup, verification, and recovery utility
 MySQLVault provides both a standalone CLI (mysqlvault) and a native desktop
 workbench (mysqlvault-desktop) for consistent-snapshot MySQL backups,
 Zstd compression, AES-256-GCM encryption, two-tier archive verification,
 and automated cron retention schedules.
EOF

# Refresh desktop launcher and GTK icon caches on install/upgrade/remove
cat > "${STAGE_DIR}/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
EOF
chmod 0755 "${STAGE_DIR}/DEBIAN/postinst"

cat > "${STAGE_DIR}/DEBIAN/postrm" <<'EOF'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
EOF
chmod 0755 "${STAGE_DIR}/DEBIAN/postrm"

mkdir -p "$(dirname "${OUT_DEB}")"
dpkg-deb --build --root-owner-group "${STAGE_DIR}" "${OUT_DEB}"

echo "==> Built Debian package: ${OUT_DEB}"