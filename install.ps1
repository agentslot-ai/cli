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

$ZipPath = Join-Path $env:TEMP ('agentslot-' + [guid]::NewGuid().ToString() + '.zip')
try {
  Write-Host "Downloading agentslot CLI (windows/$Arch) from $BaseUrl ..."
  Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $ZipPath
  try {
    $Sums = (Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -UseBasicParsing).Content -split '\r?\n'
    $Line = $Sums | Where-Object { $_ -match ("\s+" + [regex]::Escape($Asset) + "$") } | Select-Object -First 1
    if ($Line) {
      $Expected = ($Line.Trim() -split '\s+')[0].ToLowerInvariant()
      $Actual = (Get-FileHash -Algorithm SHA256 -Path $ZipPath).Hash.ToLowerInvariant()
      if ($Actual -ne $Expected) {
        throw "SHA-256 verification failed for $Asset."
      }
    }
  } catch {
    if ($_.Exception.Message -like 'SHA-256*') { throw }
  }
  Expand-Archive -Path $ZipPath -DestinationPath $InstallDir -Force
} finally {
  Remove-Item -Force $ZipPath -ErrorAction SilentlyContinue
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
