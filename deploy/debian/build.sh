#!/usr/bin/env bash
set -euo pipefail
version=${1:?Specify the release version, e.g. 1.2.3}
out=${2:?Specify an output directory}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
arch=$(dpkg --print-architecture)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"

root=$work/pilot-agent
install -d -m755 "$root/DEBIAN"
install -Dm755 deploy/pilot-agent "$root/usr/bin/pilot-agent"
install -Dm644 deploy/debian/pilot-agent.service "$root/usr/lib/systemd/system/pilot-agent.service"
install -m755 deploy/debian/postinst deploy/debian/prerm "$root/DEBIAN/"
cat > "$root/DEBIAN/control" <<CONTROL
Package: pilot-agent
Version: $version
Architecture: $arch
Maintainer: Pilot maintainers <${GITHUB_REPOSITORY_OWNER:-pilot}@users.noreply.github.com>
Section: admin
Priority: optional
Depends: ca-certificates, init-system-helpers, systemd
Description: Pilot host agent for inventory and deployments
CONTROL
file="$out/pilot-agent_${version}_${arch}.deb"
dpkg-deb --root-owner-group -Zxz --build "$root" "$file"
dpkg-deb --extract "$file" "$work/check"
cmp deploy/pilot-agent "$work/check/usr/bin/pilot-agent"
cmp deploy/debian/pilot-agent.service "$work/check/usr/lib/systemd/system/pilot-agent.service"
"$work/check/usr/bin/pilot-agent" --help
