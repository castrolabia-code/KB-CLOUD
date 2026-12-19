# KB-CLOUD - firma casera de los instaladores (Castro Labs).
# Usa sólo lo que trae Windows. La primera vez crea un certificado de firma de código propio
# en TU usuario de Windows (la clave privada no se puede exportar y nunca sale de esta PC).
# Firma los KB-CLOUD-*.exe de esta carpeta (o los archivos que se le pasen) y deja al lado
# CastroLabs-firma.cer, la parte pública que confiar.cmd instala en cada PC de la casa.
param([string[]]$Archivos)
$ErrorActionPreference = 'Stop'
$Sujeto = 'CN=Castro Labs (firma casera KB-CLOUD)'
$Carpeta = $PSScriptRoot

$cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
  Where-Object { $_.Subject -eq $Sujeto -and $_.NotAfter -gt (Get-Date).AddDays(30) -and $_.HasPrivateKey } |
  Sort-Object NotAfter -Descending | Select-Object -First 1
if (-not $cert) {
  Write-Host 'Creando el certificado de firma de Castro Labs (sólo la primera vez)...'
  # -Type CodeSigningCert: sólo sirve para firmar programas (no para sitios web ni correo).
  $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject $Sujeto `
    -CertStoreLocation Cert:\CurrentUser\My -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 `
    -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddYears(10) -FriendlyName 'KB-CLOUD firma casera'
}
$cer = Join-Path $Carpeta 'CastroLabs-firma.cer'
Export-Certificate -Cert $cert -FilePath $cer -Force | Out-Null

if (-not $Archivos) {
  $Archivos = Get-ChildItem -Path $Carpeta -Filter 'KB-CLOUD-*.exe' | ForEach-Object FullName
}
if (-not $Archivos) { Write-Host 'No encontré instaladores KB-CLOUD-*.exe en esta carpeta.'; exit 1 }

foreach ($f in $Archivos) {
  try {
    # El sello de tiempo mantiene válida la firma después de que venza el certificado (necesita Internet).
    $r = Set-AuthenticodeSignature -FilePath $f -Certificate $cert -HashAlgorithm SHA256 -TimestampServer 'http://timestamp.digicert.com'
  } catch {
    Write-Host "Sin sello de tiempo (¿sin Internet?): $f"
    $r = Set-AuthenticodeSignature -FilePath $f -Certificate $cert -HashAlgorithm SHA256
  }
  if (-not $r.SignerCertificate) { throw "No se pudo firmar $f : $($r.StatusMessage)" }
  Write-Host ("Firmado: " + (Split-Path $f -Leaf))
}
Write-Host ''
Write-Host ('Huella del certificado: ' + $cert.Thumbprint)
Write-Host 'Ahora ejecutá confiar.cmd en cada PC donde vayas a instalar (también en esta),'
Write-Host 'con CastroLabs-firma.cer en la misma carpeta. Anotá la huella para comprobarla allá.'
