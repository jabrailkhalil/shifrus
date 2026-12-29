# Windows distribution builds only. This ephemeral signer never signs updater
# manifests. Its private key stays in the hosted runner's personal store.
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][ValidateSet('Shifrus','cliknwin','clicknsearch','clicknclean')][string]$Product,
    [Parameter(Mandatory=$true)][string]$Path
)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Signing requires a disposable GitHub-hosted Windows job.'
}
$file = Get-Item -LiteralPath $Path
$base = [IO.Path]::GetFullPath($env:GITHUB_WORKSPACE).TrimEnd('\') + '\'
if (!$file.FullName.StartsWith($base,[StringComparison]::OrdinalIgnoreCase) -or
    $file.Extension -notin '.exe','.msi' -or $file.Attributes -band [IO.FileAttributes]::ReparsePoint) {
    throw 'Expected an executable or installer from this checkout.'
}
$tool = Get-ChildItem -LiteralPath (Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin') -Directory |
    Where-Object { $_.Name -match '^10\.0\.\d+\.0$' } |
    Sort-Object { [Version]$_.Name } -Descending |
    ForEach-Object { Join-Path $_.FullName 'x64\signtool.exe' } |
    Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
if (!$tool) { throw 'Windows SDK signing tool missing.' }
$ms = Get-AuthenticodeSignature -LiteralPath $tool
if ($ms.Status -ne 'Valid' -or $ms.SignerCertificate.Subject -notmatch 'O=Microsoft Corporation(,|$)') {
    throw 'Invalid Windows SDK signing tool.'
}
$subject = "CN=$Product local build $env:GITHUB_RUN_ID-$env:GITHUB_RUN_ATTEMPT"
$cert = Get-ChildItem Cert:\CurrentUser\My | Where-Object { $_.Subject -eq $subject -and $_.HasPrivateKey } | Select-Object -First 1
if (!$cert) {
    $cert = New-SelfSignedCertificate -Subject $subject -Type CodeSigningCert -CertStoreLocation Cert:\CurrentUser\My -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(90)
}
if ((Get-AuthenticodeSignature -LiteralPath $file.FullName).Status -ne 'NotSigned') { throw 'Refusing to replace an existing signature.' }
& $tool sign /s My /sha1 $cert.Thumbprint /fd SHA256 /d $Product $file.FullName
if ($LASTEXITCODE) { throw 'Authenticode signing failed.' }
$sig = Get-AuthenticodeSignature -LiteralPath $file.FullName
if ($sig.SignerCertificate.Thumbprint -ne $cert.Thumbprint -or $sig.Status -notin 'NotTrusted','UnknownError','Valid') {
    throw 'Unexpected signer or digest.'
}
Write-Output ("Temporary Authenticode on {0}, certificate SHA256 {1}" -f $file.Name,([BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($cert.RawData))).Replace('-',''))
