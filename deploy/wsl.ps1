[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet('start', 'stop', 'restart', 'resume', 'build', 'status', 'logs', 'sync', 'credentials')]
    [string]$Action = 'start',
    [ValidatePattern('^[A-Za-z0-9_.-]+$')]
    [string]$Distribution = 'Ubuntu-24.04',
    [ValidatePattern('^[A-Za-z0-9._-]+$')][string]$Version
)

$ErrorActionPreference = 'Stop'
$scriptFile = Join-Path $PSScriptRoot 'wsl.sh'
$linuxScript = & wsl.exe --distribution $Distribution --exec wslpath -u ($scriptFile.Replace('\', '/'))
if ($LASTEXITCODE -ne 0) {
    throw "Could not locate the deployment script in WSL distribution $Distribution."
}
$sourceCommit = (& git -C (Join-Path $PSScriptRoot '..') rev-parse --short HEAD | Out-String).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Cannot determine source commit.' }
if (& git -C (Join-Path $PSScriptRoot '..') status --porcelain --untracked-files=normal) { $sourceCommit += '-dirty' }
if (!$Version) { $Version = 'auto' }
& wsl.exe --distribution $Distribution --exec env "SUB2API_WINDOWS_PROFILE=$env:USERPROFILE" "SUB2API_WINDOWS_APPDATA=$env:APPDATA" "SUB2API_WINDOWS_LOCALAPPDATA=$env:LOCALAPPDATA" bash ($linuxScript | Select-Object -Last 1).Trim() $Action $Version $sourceCommit
$deploymentExitCode = $LASTEXITCODE
if ($deploymentExitCode -ne 0) {
    exit $deploymentExitCode
}

# WSL can stop when its foreground sessions end, even with systemd services.
# Keep one hidden, explicitly identifiable session while this deployment runs.
if ($Action -in @('start', 'resume', 'restart', 'stop')) {
    $distributionPattern = '--distribution\s+' + [regex]::Escape($Distribution) + '(?:\s|$)'
    $keepers = @(Get-CimInstance Win32_Process -Filter "Name = 'wsl.exe'" | Where-Object {
        $_.CommandLine -match $distributionPattern -and
        $_.CommandLine -match '--exec\s+env\s+SUB2API_WSL_KEEPALIVE=1\s+sleep\s+infinity(?:\s|$)'
    })
    if ($Action -in @('start', 'resume', 'restart') -and $keepers.Count -eq 0) {
        $keepalive = Start-Process -FilePath (Get-Command wsl.exe).Source -ArgumentList @(
            '--distribution', $Distribution, '--exec', 'env', 'SUB2API_WSL_KEEPALIVE=1', 'sleep', 'infinity'
        ) -WindowStyle Hidden -PassThru
        Write-Output "WSL background session active (PID $($keepalive.Id))."
    } elseif ($Action -eq 'stop') {
        foreach ($keeper in $keepers) {
            Stop-Process -Id $keeper.ProcessId -ErrorAction SilentlyContinue
        }
    }
}
exit 0
