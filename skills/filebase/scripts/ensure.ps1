$ProgressPreference = 'SilentlyContinue'
$ErrorActionPreference = 'Stop'

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
try {
  [Console]::OutputEncoding = $utf8NoBom
} catch {}
$OutputEncoding = $utf8NoBom

function Escape-JsonString([string]$text) {
  if ($null -eq $text) {
    return ''
  }
  $sb = New-Object System.Text.StringBuilder
  foreach ($ch in $text.ToCharArray()) {
    switch ([int]$ch) {
      92 { [void]$sb.Append('\\') }
      34 { [void]$sb.Append('\"') }
      8  { [void]$sb.Append('\b') }
      12 { [void]$sb.Append('\f') }
      10 { [void]$sb.Append('\n') }
      13 { [void]$sb.Append('\r') }
      9  { [void]$sb.Append('\t') }
      default {
        if ([int]$ch -lt 32) {
          [void]$sb.Append(('\u{0:x4}' -f [int]$ch))
        } else {
          [void]$sb.Append($ch)
        }
      }
    }
  }
  return $sb.ToString()
}

function Write-BootstrapError([string]$message) {
  $escaped = Escape-JsonString $message
  [Console]::Out.WriteLine(('{"status":"failed","errors":[{"code":"bootstrap_failed","at":"bootstrap","msg":"' + $escaped + '"}]}'))
  exit 1
}

function Download-File([string]$url, [string]$dest) {
  $req = [System.Net.HttpWebRequest]::Create($url)
  $req.Method = 'GET'
  $req.AllowAutoRedirect = $true
  $req.Timeout = 10000
  $req.ReadWriteTimeout = 60000
  $req.UserAgent = 'filebase-ensure'

  $resp = $null
  $inStream = $null
  $outStream = $null
  try {
    $resp = $req.GetResponse()
    $inStream = $resp.GetResponseStream()
    $outStream = [System.IO.File]::Open($dest, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    $inStream.CopyTo($outStream)
  } finally {
    if ($null -ne $outStream) { $outStream.Dispose() }
    if ($null -ne $inStream) { $inStream.Dispose() }
    if ($null -ne $resp) { $resp.Dispose() }
  }
}

try {
  $skillDir = Split-Path -Parent $PSScriptRoot

  if (-not [string]::IsNullOrWhiteSpace($env:FILEBASE_BIN)) {
    if (-not (Test-Path -LiteralPath $env:FILEBASE_BIN -PathType Leaf)) {
      Write-BootstrapError "FILEBASE_BIN does not exist: $($env:FILEBASE_BIN)"
    }
    $resolvedBin = (Resolve-Path -LiteralPath $env:FILEBASE_BIN).Path
    $ver = 'custom'
    $versionFile = Join-Path $skillDir 'VERSION'
    if (Test-Path -LiteralPath $versionFile -PathType Leaf) {
      $candidateVer = ([System.IO.File]::ReadAllText($versionFile, $utf8NoBom)).Trim()
      if (-not [string]::IsNullOrWhiteSpace($candidateVer)) {
        $ver = $candidateVer
      }
    }
    [Console]::Out.WriteLine(('{"status":"ok","version":"' + (Escape-JsonString $ver) + '","bin":"' + (Escape-JsonString $resolvedBin) + '"}'))
    exit 0
  }

  $versionFile = Join-Path $skillDir 'VERSION'
  if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) {
    Write-BootstrapError "missing VERSION file: $versionFile"
  }
  $version = ([System.IO.File]::ReadAllText($versionFile, $utf8NoBom)).Trim()
  if ([string]::IsNullOrWhiteSpace($version) -or $version -match '[\s/\\]') {
    Write-BootstrapError 'invalid VERSION value'
  }

  $defaultBases = @(
    'https://cnb.cool/xiong/filebase/-/releases/download',
    'https://github.com/YangtzeCoder/filebase/releases/download'
  )

  if ($null -ne $env:FILEBASE_DOWNLOAD_BASE_URL -and $env:FILEBASE_DOWNLOAD_BASE_URL -ne '') {
    $customBase = $env:FILEBASE_DOWNLOAD_BASE_URL.Trim().TrimEnd('/')
    if ([string]::IsNullOrWhiteSpace($customBase)) {
      Write-BootstrapError 'FILEBASE_DOWNLOAD_BASE_URL is empty'
    }
    $releaseBases = @($customBase)
  } else {
    $releaseBases = $defaultBases
  }

  $rawArch = $null
  try {
    $rawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
  } catch {
    $rawArch = $null
  }
  if ([string]::IsNullOrWhiteSpace($rawArch)) {
    if (-not [string]::IsNullOrWhiteSpace($env:PROCESSOR_ARCHITEW6432)) {
      $rawArch = $env:PROCESSOR_ARCHITEW6432
    } else {
      $rawArch = $env:PROCESSOR_ARCHITECTURE
    }
  }
  if ([string]::IsNullOrWhiteSpace($rawArch)) {
    Write-BootstrapError 'cannot determine Windows architecture'
  }

  switch ($rawArch.ToUpperInvariant()) {
    'X64'   { $arch = 'amd64' }
    'AMD64' { $arch = 'amd64' }
    'ARM64' { $arch = 'arm64' }
    default { Write-BootstrapError "unsupported Windows architecture: $rawArch" }
  }

  $asset = "filebase-v$version-windows-$arch.exe"

  $localAppData = $env:LOCALAPPDATA
  if ([string]::IsNullOrWhiteSpace($localAppData)) {
    $localAppData = [Environment]::GetFolderPath('LocalApplicationData')
  }
  if ([string]::IsNullOrWhiteSpace($localAppData)) {
    Write-BootstrapError 'cannot determine LOCALAPPDATA directory'
  }

  $cacheDir = Join-Path $localAppData "filebase\bin\v$version"
  $binPath = Join-Path $cacheDir 'filebase.exe'

  if (-not (Test-Path -LiteralPath $binPath -PathType Leaf)) {
    try {
      [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    } catch {}

    New-Item -ItemType Directory -Path $cacheDir -Force | Out-Null

    $tmpBin = Join-Path $cacheDir ".filebase.tmp.$PID.exe"
    $tmpSums = Join-Path $cacheDir ".checksums.tmp.$PID"

    try {
      $downloaded = $false
      $errors = New-Object System.Collections.Generic.List[string]

      foreach ($base in $releaseBases) {
        Remove-Item -LiteralPath $tmpBin, $tmpSums -Force -ErrorAction SilentlyContinue
        try {
          $sumsUrl = "$base/v$version/checksums.txt"
          $binUrl = "$base/v$version/$asset"

          Download-File $sumsUrl $tmpSums

          $expectedSha = $null
          foreach ($line in [System.IO.File]::ReadAllLines($tmpSums, $utf8NoBom)) {
            if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
              if ($Matches[2] -eq $asset) {
                $expectedSha = $Matches[1].ToLowerInvariant()
                break
              }
            }
          }
          if ([string]::IsNullOrWhiteSpace($expectedSha)) {
            throw "checksum entry not found for $asset"
          }

          Download-File $binUrl $tmpBin

          $actualSha = (Get-FileHash -LiteralPath $tmpBin -Algorithm SHA256).Hash.ToLowerInvariant()
          if ($actualSha -ne $expectedSha) {
            throw "SHA-256 checksum mismatch for $asset"
          }

          $downloaded = $true
          break
        } catch {
          $errMsg = $_.Exception.Message
          if ([string]::IsNullOrWhiteSpace($errMsg)) {
            $errMsg = 'download failed'
          }
          [void]$errors.Add("${base}: $errMsg")
        }
      }

      if (-not $downloaded) {
        Write-BootstrapError ("failed to fetch $asset (" + ($errors -join '; ') + ')')
      }

      try {
        Move-Item -LiteralPath $tmpBin -Destination $binPath -Force
      } catch {
        if (-not (Test-Path -LiteralPath $binPath -PathType Leaf)) {
          throw
        }
      }
    } finally {
      Remove-Item -LiteralPath $tmpBin, $tmpSums -Force -ErrorAction SilentlyContinue
    }
  }

  [Console]::Out.WriteLine(('{"status":"ok","version":"' + (Escape-JsonString $version) + '","bin":"' + (Escape-JsonString $binPath) + '"}'))
  exit 0
} catch {
  $msg = $_.Exception.Message
  if ([string]::IsNullOrWhiteSpace($msg)) {
    $msg = 'bootstrap failed'
  }
  Write-BootstrapError $msg
}
