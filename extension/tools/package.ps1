# Windows PowerShell or pwsh. Only the files shipped in the extension.
param([Parameter(Mandatory=$true)][string]$Destination)
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$root=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$dest=[IO.Directory]::CreateDirectory($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)).FullName
$files=@('adblock.js','ad-counts.js','site-scope.js','ads-easy.json','ads-ru.json','ads-privacy.json','ads-away.json','NOTICE-Ads.txt',
  'aliases.dat','claude-filter.js','clean-link.js','clock.js','domains.js','firefox-bridge.js','icon.png',
  'LICENSE-AdGuard.txt','LICENSE-Link-Wash.txt','LICENSE-Time-Travel.txt','link-rules.js','manifest.json',
  'NOTICE-AdAway.txt','popup.css','popup.html','popup.js','privacy.js','region.js','site-index.js','worker.js')
$diff=Compare-Object -ReferenceObject $files -DifferenceObject @(Get-ChildItem -LiteralPath "$root/src" -Force -Name)
if($diff){throw 'Review the extension file allowlist first'}
$version=(Get-Content -LiteralPath "$root/src/manifest.json" -Raw | ConvertFrom-Json).version
if($version -notmatch '^\d+\.\d+\.\d+$'){throw 'Invalid version'}
foreach($browser in 'Firefox','Chrome'){
  $output=Join-Path $dest "Shifrus-$version-$browser.zip"
  $archive=[IO.Compression.ZipFile]::Open($output,[IO.Compression.ZipArchiveMode]::Create)
  try {
    foreach($name in $files){
      $file=Join-Path "$root/src" $name
      if($browser -eq 'Firefox' -and $name -eq 'manifest.json'){$file="$root/firefox/manifest.json"}
      if((Get-Item -LiteralPath $file).Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'No links'}
      if($name -eq 'manifest.json' -and (Get-Content -LiteralPath $file -Raw|ConvertFrom-Json).version -ne $version){throw 'Version mismatch'}
      $entry=$archive.CreateEntry($name)
      $entry.LastWriteTime=[DateTimeOffset]::new(2000,1,1,0,0,0,[TimeSpan]::Zero)
      $target=$entry.Open()
      try{
        $data=[IO.File]::ReadAllBytes($file)
        $target.Write($data,0,$data.Length)
      }finally{$target.Dispose()}
    }
  }finally{$archive.Dispose()}
  Get-FileHash -LiteralPath $output -Algorithm SHA256
}
