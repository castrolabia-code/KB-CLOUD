#!/usr/bin/env bash
# Builds the Windows installer dist/KB-CLOUD-VALHALLA-<version>-Setup-x64.exe with NSIS (makensis):
# kbcloud-server.exe (with the web panel) and KbCloud.exe + KbCloudAdmin.exe. By default the apps
# are framework-dependent and the installer downloads the .NET 10 Desktop Runtime from Microsoft when
# the PC lacks it (small installer). OFFLINE=1 builds the larger installer that carries the runtime. Installer texts come from packages/i18n/locales (installer.*).
# Needs: go, node (web panel), dotnet 10 SDK, makensis 3 (apt install nsis). Runs on Linux or Windows (Git Bash).
# The installer is NOT code-signed (no certificate): Windows SmartScreen will warn.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-0.3.0-dev}"
WORK="$ROOT/dist/installer-work"
rm -rf "${WORK:?}"
mkdir -p "$WORK/dist/apps" "$WORK/assets"

# 1. Server (+ embedded panel unless SKIP_WEB=1).
VERSION="$VERSION" bash "$ROOT/scripts/build-server.sh" > /dev/null
cp "$ROOT/dist/kbcloud-server-$VERSION-windows-amd64.exe" "$WORK/dist/kbcloud-server.exe"

# 2. Both WPF apps into one folder: one copy of the runtime instead of one per app.
SC=false; SUFFIX=""; DEFS=()
if [ "${OFFLINE:-0}" = 1 ]; then SC=true; SUFFIX="-offline"; DEFS=(-DOFFLINE); fi
for proj in apps/windows/KbCloud.Windows/KbCloud.Windows.csproj apps/server-admin/KbCloud.Admin/KbCloud.Admin.csproj; do
  DOTNET_CLI_TELEMETRY_OPTOUT=1 dotnet publish "$ROOT/$proj" -c Release -r win-x64 --self-contained $SC \
    -p:DebugType=none -p:SatelliteResourceLanguages=es%3Ben%3Bpt -o "$WORK/dist/apps" | grep -E "error|warning" || true
  test -f "$WORK/dist/apps/$(basename "${proj%/*}" | sed "s/KbCloud.Windows/KbCloud/;s/KbCloud.Admin/KbCloudAdmin/").exe"
done

# 3. Assets, texts and the exact list of files the uninstaller may remove.
cp "$ROOT/packages/design-system/assets/brand/kb-cloud.ico" "$WORK/assets/"
cp "$ROOT/LICENSE" "$WORK/assets/LICENSE.txt"
cp "$ROOT/NOTICE" "$WORK/assets/NOTICE.txt"
python3 - "$ROOT" "$WORK" <<'PY'
import json, os, sys
root, work = sys.argv[1], sys.argv[2]
langs = {"es": "LANG_SPANISH", "en": "LANG_ENGLISH", "pt": "LANG_PORTUGUESEBR"}
def esc(s):  # NSIS string escaping: $ starts variables, $\" and $\n are the escapes
    return s.replace("$", "$$").replace('"', '$\\"').replace("\n", "$\\n")
with open(os.path.join(work, "strings.nsh"), "w", encoding="utf-8-sig") as f:
    for code, lang in langs.items():
        cat = json.load(open(os.path.join(root, "packages/i18n/locales", code + ".json"), encoding="utf-8"))["installer"]
        for k, v in cat.items():
            f.write(f'LangString T_{k} ${{{lang}}} "{esc(v)}"\n')
apps = os.path.join(work, "dist", "apps")
lines, dirs = [], []
for d, subdirs, files in os.walk(apps):
    rel = os.path.relpath(d, apps)
    for name in files:
        lines.append('Delete "$INSTDIR\\' + (name if rel == "." else rel.replace("/", "\\") + "\\" + name) + '"')
    if rel != ".":
        dirs.append(rel.replace("/", "\\"))
for d in sorted(dirs, key=lambda x: -x.count("\\")):
    lines.append('RMDir "$INSTDIR\\' + d + '"')
open(os.path.join(work, "uninstall-list.nsh"), "w", encoding="utf-8-sig").write("\n".join(lines) + "\n")
PY

# 4. makensis.
NUM="$(echo "$VERSION" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+')"
OUT="$ROOT/dist/KB-CLOUD-VALHALLA-$VERSION-Setup-x64$SUFFIX.exe"
makensis -V2 -INPUTCHARSET UTF8 "${DEFS[@]}" \
  -DVERSION="$VERSION" -DVIVERSION="$NUM.0" -DOUTFILE="$OUT" \
  -DDIST="$WORK/dist" -DASSETS="$WORK/assets" -DSTRINGS="$WORK/strings.nsh" -DUNINSTALL_LIST="$WORK/uninstall-list.nsh" \
  "$ROOT/packages/installer/windows/kbcloud.nsi"
(cd "$ROOT/dist" && sha256sum "$(basename "$OUT")" > "$(basename "$OUT").sha256" && ls -la "$(basename "$OUT")" && cat "$(basename "$OUT").sha256")
