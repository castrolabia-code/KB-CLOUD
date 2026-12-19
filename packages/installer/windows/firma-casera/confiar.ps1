# KB-CLOUD - marca como confiable el certificado de firma casera de Castro Labs en esta PC.
# Instala SOLO la parte pública (CastroLabs-firma.cer, al lado de este script) en
# "Entidades de certificación raíz de confianza" y "Editores de confianza" del equipo.
# Se niega si el certificado no es el de Castro Labs o si sirve para algo más que firmar programas.
# Para quitarlo: confiar.cmd -Quitar
param([switch]$Quitar)
$ErrorActionPreference = 'Stop'
$Sujeto = 'CN=Castro Labs (firma casera KB-CLOUD)'
$CodeSigning = '1.3.6.1.5.5.7.3.3'

$admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) {
  $args2 = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$PSCommandPath`"")
  if ($Quitar) { $args2 += '-Quitar' }
  Start-Process powershell.exe -Verb RunAs -ArgumentList $args2
  exit
}

$tiendas = 'Cert:\LocalMachine\Root', 'Cert:\LocalMachine\TrustedPublisher'
if ($Quitar) {
  foreach ($t in $tiendas) { Get-ChildItem $t | Where-Object Subject -eq $Sujeto | Remove-Item }
  Write-Host 'Listo: esta PC ya no confía en la firma casera de Castro Labs.'
  Read-Host 'Enter para cerrar'; exit
}

$cer = Join-Path $PSScriptRoot 'CastroLabs-firma.cer'
if (-not (Test-Path $cer)) { Write-Host "Falta $cer"; Read-Host 'Enter para cerrar'; exit 1 }
$c = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 $cer
$eku = @($c.Extensions | Where-Object { $_ -is [System.Security.Cryptography.X509Certificates.X509EnhancedKeyUsageExtension] } |
  ForEach-Object { $_.EnhancedKeyUsages } | ForEach-Object Value)
if ($c.Subject -ne $Sujeto -or $c.Issuer -ne $Sujeto -or $eku.Count -ne 1 -or $eku[0] -ne $CodeSigning -or $c.HasPrivateKey) {
  Write-Host 'Este certificado no es el de firma casera de Castro Labs: no se instaló nada.'
  Read-Host 'Enter para cerrar'; exit 1
}
Write-Host ('Huella: ' + $c.Thumbprint)
Write-Host 'Comprobá que sea la misma que mostró firmar.cmd.'
if ((Read-Host 'Escribí SI para confiar en ella') -ne 'SI') { Write-Host 'Cancelado.'; Read-Host 'Enter para cerrar'; exit }
foreach ($t in $tiendas) { Import-Certificate -FilePath $cer -CertStoreLocation $t | Out-Null }
Write-Host 'Listo: los instaladores firmados por Castro Labs se reconocen en esta PC.'
Read-Host 'Enter para cerrar'
