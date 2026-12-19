#!/usr/bin/env bash
# Builds the two Windows installers with NSIS (makensis):
#   dist/KB-CLOUD-VALHALLA-<version>-Server-Setup-x64.exe  kbcloud-server.exe (with the web panel) + KbCloudAdmin.exe
#   dist/KB-CLOUD-VALHALLA-<version>-Setup-x64.exe         KbCloud.exe, the app for every PC
# By default the apps are framework-dependent and the installer downloads the .NET 10 Desktop Runtime
# from Microsoft when the PC lacks it (small installers). OFFLINE=1 builds larger installers that carry
# the runtime. EDITIONS="server client" picks which ones. Installer texts come from packages/i18n/locales (installer.*).
# Needs: go, node (web panel), dotnet 10 SDK, makensis 3 (apt install nsis). Runs on Linux or Windows (Git Bash).
# The installers are NOT code-signed (no certificate): Windows SmartScreen will warn.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-0.3.0-dev}"
EDITIONS="${EDITIONS:-server client}"
WORK="$ROOT/dist/installer-work"
rm -rf "${WORK:?}"
mkdir -p "$WORK/assets"
SC=false; SUFFIX=""; DEFS=()
if [ "${OFFLINE:-0}" = 1 ]; then SC=true; SUFFIX="-offline"; DEFS=(-DOFFLINE); fi

publish() { # project, output folder, expected exe
  DOTNET_CLI_TELEMETRY_OPTOUT=1 dotnet publish "$ROOT/$1" -c Release -r win-x64 --self-contained $SC \
    -p:DebugType=none -p:SatelliteResourceLanguages=es%3Ben%3Bpt -o "$2" | grep -E "error|warning" || true
  test -f "$2/$3"
}

# 1. Apps: the server edition gets the engine (+ embedded panel unless SKIP_WEB=1) and the admin app;
#    the client edition gets KbCloud.exe. "legacy" is the client of the former all-in-one installer,
#    whose files the server installer removes when it updates such an install.
mkdir -p "$WORK/server/apps" "$WORK/client/apps" "$WORK/legacy"
if [[ " $EDITIONS " == *" server "* ]]; then
  VERSION="$VERSION" bash "$ROOT/scripts/build-server.sh" > /dev/null
  cp "$ROOT/dist/kbcloud-server-$VERSION-windows-amd64.exe" "$WORK/server/apps/kbcloud-server.exe"
  publish apps/server-admin/KbCloud.Admin/KbCloud.Admin.csproj "$WORK/server/apps" KbCloudAdmin.exe
fi
publish apps/windows/KbCloud.Windows/KbCloud.Windows.csproj "$WORK/client/apps" KbCloud.exe

# 2. Assets, texts and the exact lists of files the uninstallers may remove.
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
def tree(apps):
    files, dirs = [], []
    for d, _, names in os.walk(apps):
        rel = os.path.relpath(d, apps)
        for n in names:
            files.append(n if rel == "." else rel.replace("/", "\\") + "\\" + n)
        if rel != ".":
            dirs.append(rel.replace("/", "\\"))
    return files, sorted(dirs, key=lambda x: -x.count("\\"))
def write(path, files, dirs):
    lines = ['Delete "$INSTDIR\\' + f + '"' for f in files] + ['RMDir "$INSTDIR\\' + d + '"' for d in dirs]
    open(path, "w", encoding="utf-8-sig").write("\n".join(lines) + "\n")
server, client = tree(os.path.join(work, "server", "apps")), tree(os.path.join(work, "client", "apps"))
write(os.path.join(work, "server", "uninstall-list.nsh"), *server)
write(os.path.join(work, "client", "uninstall-list.nsh"), *client)
keep = set(server[0])
write(os.path.join(work, "legacy", "list.nsh"), [f for f in client[0] if f not in keep], client[1])
PY

# 3. makensis, once per edition.
NUM="$(echo "$VERSION" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+')"
for ed in $EDITIONS; do
  case "$ed" in server) NAME="Server-Setup" ;; client) NAME="Setup" ;; *) echo "unknown edition $ed" >&2; exit 2 ;; esac
  OUT="$ROOT/dist/KB-CLOUD-VALHALLA-$VERSION-$NAME-x64$SUFFIX.exe"
  makensis -V2 -INPUTCHARSET UTF8 "${DEFS[@]}" -DEDITION="$ed" \
    -DVERSION="$VERSION" -DVIVERSION="$NUM.0" -DOUTFILE="$OUT" \
    -DDIST="$WORK/$ed" -DASSETS="$WORK/assets" -DSTRINGS="$WORK/strings.nsh" \
    -DUNINSTALL_LIST="$WORK/$ed/uninstall-list.nsh" -DLEGACY_LIST="$WORK/legacy/list.nsh" \
    "$ROOT/packages/installer/windows/kbcloud.nsi"
  (cd "$ROOT/dist" && sha256sum "$(basename "$OUT")" > "$(basename "$OUT").sha256" && ls -la "$(basename "$OUT")")
done
