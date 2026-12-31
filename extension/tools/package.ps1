# Windows PowerShell or pwsh. Only the files shipped in the extension.
param(
  [Parameter(Mandatory=$true)][string]$Destination,
  [switch]$WithUBlock,
  [switch]$Locked,
  [string]$EngineCache
)
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$root=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$dest=[IO.Directory]::CreateDirectory($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)).FullName
# Optional engine discovery includes all three local browser checks.
if ($WithUBlock) {
  $arguments = @('-B', (Join-Path $root 'engine/build.py'), $dest)
  if ($Locked) { $arguments += '--locked' }
  if ($EngineCache) { $arguments += @('--cache', $EngineCache) }
  if (Get-Command -Name py -ErrorAction SilentlyContinue) {
    & py -3 @arguments
  } else {
    & python @arguments
  }
  if ($LASTEXITCODE -ne 0) { throw 'Local browser checks failed. Previous build retained.' }
  return
}
if (!$EngineCache) { $EngineCache=Join-Path ([IO.Path]::GetTempPath()) 'Shifrus-EngineCache' }
# Default release path only consumes reviewed versions and digests.
$arguments = @('-B', (Join-Path $root 'engine/assemble.py'), $dest, '--cache', $EngineCache, '--locked')
if (Get-Command -Name py -ErrorAction SilentlyContinue) {
  & py -3 @arguments
} else {
  & python @arguments
}
if ($LASTEXITCODE -ne 0) { throw 'Verified package build failed' }
