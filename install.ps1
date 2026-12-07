$ErrorActionPreference = 'Stop'

$Repo = if ($env:AGENTSLOT_REPO) { $env:AGENTSLOT_REPO } else { 'agentslot-ai/cli' }
if ($env:AGENTSLOT_DOWNLOAD_BASE) {
  $BaseUrl = $env:AGENTSLOT_DOWNLOAD_BASE.TrimEnd('/')
} elseif ($env:AGENTSLOT_VERSION) {
  $BaseUrl = "https://github.com/$Repo/releases/download/$($env:AGENTSLOT_VERSION)"
} else {
  $BaseUrl = "https://github.com/$Repo/releases/latest/download"
}

$Arch = 'amd64'
$Asset = "agentslot-windows-$Arch.zip"
$InstallDir = Join-Path $env:LOCALAPPDATA 'AgentSlot\cli'
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# Downloads with a connect timeout, a low-speed cutoff and resume (curl.exe, or
# Invoke-WebRequest where curl.exe is absent); retries up to 5 times with growing backoff.
function Save-AgentSlotDownload {
  param([string]$Url, [string]$OutFile, [switch]$Quiet)
  $Curl = Get-Command curl.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
  for ($Try = 1; ; $Try++) {
    if ($Curl) {
      $CurlArgs = @('-fL', '--connect-timeout', '15', '--speed-limit', '1024', '--speed-time', '20', '-o', $OutFile)
      if ($Quiet) { $CurlArgs += '-sS' } else { $CurlArgs += '--progress-bar' }
      if ((Test-Path -LiteralPath $OutFile) -and (Get-Item -LiteralPath $OutFile).Length -gt 0) { $CurlArgs += @('-C', '-') }
      & $Curl.Source @CurlArgs $Url
      $Code = $LASTEXITCODE
      if ($Code -eq 0) { return }
      if ($Code -in 22, 33, 36) { Remove-Item -Force -LiteralPath $OutFile -ErrorAction SilentlyContinue }
      $Reason = "curl exit code $Code"
    } else {
      try {
        Invoke-WebRequest -Uri $Url -OutFile $OutFile -UseBasicParsing -TimeoutSec 300
        return
      } catch {
        $Reason = $_.Exception.Message
        Remove-Item -Force -LiteralPath $OutFile -ErrorAction SilentlyContinue
      }
    }
    if ($Try -ge 5) { throw "Download failed after 5 attempts ($Reason): $Url" }
    $Wait = $Try * 3
    Write-Host "Download interrupted ($Reason); retrying in $Wait s (attempt $($Try + 1)/5) ..."
    Start-Sleep -Seconds $Wait
  }
}

$ZipPath = Join-Path $env:TEMP ('agentslot-' + [guid]::NewGuid().ToString() + '.zip')
$SumsPath = "$ZipPath.SHA256SUMS"
try {
  Write-Host "Downloading agentslot CLI (windows/$Arch) from $BaseUrl ..."
  Save-AgentSlotDownload -Url "$BaseUrl/$Asset" -OutFile $ZipPath
  Save-AgentSlotDownload -Url "$BaseUrl/SHA256SUMS" -OutFile $SumsPath -Quiet
  $Line = Get-Content -LiteralPath $SumsPath | Where-Object { $_ -match ("\s+" + [regex]::Escape($Asset) + "$") } | Select-Object -First 1
  if ($Line) {
    $Expected = ($Line.Trim() -split '\s+')[0].ToLowerInvariant()
    $Actual = (Get-FileHash -Algorithm SHA256 -Path $ZipPath).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
      throw "SHA-256 verification failed for $Asset."
    }
  }
  Expand-Archive -Path $ZipPath -DestinationPath $InstallDir -Force
} finally {
  Remove-Item -Force $ZipPath, $SumsPath -ErrorAction SilentlyContinue
}

$UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not $UserPath) { $UserPath = '' }
$Parts = $UserPath -split ';' | Where-Object { $_ }
if ($Parts -notcontains $InstallDir) {
  $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
  [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
  $env:Path = "$env:Path;$InstallDir"
}

Write-Host "Installed: $InstallDir\agentslot.exe"
Write-Host "Run 'agentslot info', 'agentslot skill install', or 'agentslot auth login' to get started."
