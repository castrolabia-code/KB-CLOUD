# Builds kbcloud-server.exe (Windows x64) into dist\ with a SHA-256 checksum.
$ErrorActionPreference = "Stop"
$Version = if ($env:VERSION) { $env:VERSION } else { "0.1.0-dev" }
Push-Location (Join-Path $PSScriptRoot "..\apps\server")
try {
  $commit = (git rev-parse HEAD 2>$null); if (-not $commit) { $commit = "unknown" }
  $pkg = "github.com/castrolabia-code/kb-cloud/apps/server/internal/buildinfo"
  $date = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
  $ldflags = "-s -w -X $pkg.Version=$Version -X $pkg.Commit=$commit -X $pkg.Date=$date"
  $out = Join-Path $PSScriptRoot "..\dist"
  New-Item -ItemType Directory -Force $out | Out-Null
  $env:CGO_ENABLED = "0"; $env:GOOS = "windows"; $env:GOARCH = "amd64"
  $exe = Join-Path $out "kbcloud-server-$Version-windows-amd64.exe"
  go build -trimpath -ldflags $ldflags -o $exe ./cmd/kbcloud-server
  $h = (Get-FileHash -Algorithm SHA256 $exe).Hash.ToLower()
  "$h  $(Split-Path $exe -Leaf)" | Tee-Object -FilePath (Join-Path $out "SHA256SUMS-$Version.txt")
} finally { Pop-Location }
