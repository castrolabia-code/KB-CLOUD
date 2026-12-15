# Downloads the .NET 10 Desktop Runtime installer from Microsoft (the official aka.ms link that
# dotnet-install.ps1 uses) and accepts it only if its Authenticode signature is valid and Microsoft's.
# Exit codes: 0 = ready at -Out, 1 = download failed, 2 = bad signature (the file is deleted).
param([Parameter(Mandatory = $true)][string]$Out)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
try {
    Invoke-WebRequest -UseBasicParsing -Uri 'https://aka.ms/dotnet/10.0/windowsdesktop-runtime-win-x64.exe' -OutFile $Out
} catch {
    Write-Output $_.Exception.Message
    exit 1
}
$sig = Get-AuthenticodeSignature -LiteralPath $Out
if ($sig.Status -ne 'Valid' -or $sig.SignerCertificate.Subject -notlike '*O=Microsoft Corporation*') {
    Write-Output "signature: $($sig.Status) $($sig.SignerCertificate.Subject)"
    Remove-Item -LiteralPath $Out -Force
    exit 2
}
exit 0
