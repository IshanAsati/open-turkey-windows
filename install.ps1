<#
.SYNOPSIS
    Installs Open Turkey as a Windows service.

.DESCRIPTION
    Builds the binary, installs it to Program Files, creates the data directory
    with a restricted ACL, registers the service and starts it.

    This mirrors what `make install` does on Linux, with one important
    difference: Windows cannot overwrite a running .exe. The script therefore
    stops and removes the service before copying files.

.PARAMETER SkipBuild
    Use an already-built binary instead of running `go build`.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File install.ps1
#>
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [switch]$SkipBuild
)

$ErrorActionPreference = 'Stop'

# ---------------------------------------------------------------------------
# Configuration
# ---------------------------------------------------------------------------

$ServiceName = 'OpenTurkey'
$DisplayName = 'Open Turkey'
$Description = 'Productivity blocker: keeps distracting sites and applications blocked.'

$InstallDir = Join-Path $env:ProgramFiles 'open-turkey'
$ExePath    = Join-Path $InstallDir 'open-turkey.exe'
$DataDir    = Join-Path $env:ProgramData 'open-turkey'
$SourceExe  = Join-Path $PSScriptRoot 'dist\open-turkey.exe'

function Write-Step {
    param([string]$Message)
    Write-Host ">> $Message" -ForegroundColor Cyan
}

Write-Step 'Open Turkey - Windows installation'

# ---------------------------------------------------------------------------
# 1. Build
# ---------------------------------------------------------------------------

if (-not $SkipBuild) {
    Write-Step 'Building the binary...'

    $env:CGO_ENABLED = '0'

    # Generates the .syso carrying the manifest (requireAdministrator) and the
    # version info. go build only embeds rsrc_windows_*.syso files that sit in
    # the SAME directory as the main package sources.
    #
    # If the tool is unavailable we warn but continue: the binary still builds
    # without a manifest and the runtime privilege check still protects, only
    # with a less clear UAC prompt.
    $winres = Get-Command go-winres -ErrorAction SilentlyContinue
    if ($winres) {
        Write-Step 'Generating the manifest and version information...'
        & go-winres make --in 'cmd/open-turkey/winres/winres.json' --out 'cmd/open-turkey/rsrc'
        if ($LASTEXITCODE -ne 0) {
            Write-Warning 'go-winres failed; the binary will be built without a manifest.'
        }
    } else {
        Write-Warning 'go-winres not found. Install it with: go install github.com/tc-hib/go-winres@latest'
        Write-Warning 'The binary will be built without the requireAdministrator manifest.'
    }

    & go build -o $SourceExe ./cmd/open-turkey
    if ($LASTEXITCODE -ne 0) {
        throw "Build failed (go build returned $LASTEXITCODE)."
    }
} else {
    if (-not (Test-Path $SourceExe)) {
        throw "Binary not found at $SourceExe and -SkipBuild was specified."
    }
    Write-Step 'Using the existing binary (-SkipBuild)'
}

# ---------------------------------------------------------------------------
# 2. Stop and remove any existing service
# ---------------------------------------------------------------------------
#
# Mandatory before copying: Windows locks the file of a running .exe
# (ERROR_SHARING_VIOLATION). On Linux the old binary survives a rename because
# the inode stays open; there is no equivalent mechanism here.

$existingService = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue

if ($existingService) {
    Write-Step 'Stopping the existing service...'

    if ($existingService.Status -ne 'Stopped') {
        Stop-Service -Name $ServiceName -Force
        $existingService.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))
    }

    Write-Step 'Removing the old service registration...'
    & sc.exe delete $ServiceName | Out-Null

    # sc.exe delete is asynchronous: the registration disappears only after the
    # process exits.
    $attempts = 0
    while ((Get-Service -Name $ServiceName -ErrorAction SilentlyContinue) -and $attempts -lt 30) {
        Start-Sleep -Milliseconds 500
        $attempts++
    }
}

# ---------------------------------------------------------------------------
# 3. Copy the binary
# ---------------------------------------------------------------------------

Write-Step "Installing to $InstallDir..."

if (-not (Test-Path $InstallDir)) {
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
}

Copy-Item -Path $SourceExe -Destination $ExePath -Force

# ---------------------------------------------------------------------------
# 4. Data directory with a restricted ACL
# ---------------------------------------------------------------------------
#
# This is the Windows equivalent of a root-owned /var/lib: the database must not
# be writable by a standard user, otherwise the block could be trivially
# bypassed by editing the active_blocks table.

Write-Step "Creating the data directory at $DataDir..."

if (-not (Test-Path $DataDir)) {
    New-Item -ItemType Directory -Path $DataDir -Force | Out-Null
}

# Administrators and SYSTEM: full control. Users: read and execute only.
& icacls $DataDir /inheritance:r | Out-Null
& icacls $DataDir /grant '*S-1-5-32-544:(OI)(CI)F'    | Out-Null  # Administrators
& icacls $DataDir /grant '*S-1-5-18:(OI)(CI)F'        | Out-Null  # SYSTEM
& icacls $DataDir /grant '*S-1-5-32-545:(OI)(CI)RX'   | Out-Null  # Users

if ($LASTEXITCODE -ne 0) {
    throw 'Failed to apply permissions to the data directory.'
}

# ---------------------------------------------------------------------------
# 5. Register the service
# ---------------------------------------------------------------------------
#
# IMPORTANT: use New-Service, not `sc.exe create`.
#
# sc.exe parses its own command line, so a binPath containing spaces
# ("C:\Program Files\open-turkey\open-turkey.exe") is split into separate
# arguments and the call fails with error 1639 (ERROR_INVALID_COMMAND_LINE).
# Every quoting variant reachable from PowerShell 5.1 hits this. New-Service
# goes through the SCM API, so the path is passed as a single string.
#
# Without -Credential the service runs as LocalSystem, which is what we need:
# the daemon must write the hosts file and the firewall rules.

Write-Step "Registering the service $ServiceName..."

$binaryPathName = '"{0}" daemon' -f $ExePath

New-Service -Name $ServiceName `
    -BinaryPathName $binaryPathName `
    -DisplayName $DisplayName `
    -Description $Description `
    -StartupType Automatic | Out-Null

if (-not (Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)) {
    throw 'Failed to create the service.'
}

# ---------------------------------------------------------------------------
# 6. Restart automatically on failure
# ---------------------------------------------------------------------------
#
# Equivalent to systemd's Restart=always / RestartSec=5. Without it, killing the
# daemon from Task Manager would disable blocking permanently, which is exactly
# the attempt the product must resist.
#
# `sc.exe failure` is safe here: its arguments contain no spaces or paths.
# 86400 = reset the failure counter every 24 hours.

Write-Step 'Configuring automatic restart on failure...'

& sc.exe failure $ServiceName reset= 86400 `
    actions= restart/5000/restart/5000/restart/5000 | Out-Null

if ($LASTEXITCODE -ne 0) {
    Write-Warning 'Could not configure automatic restart on failure.'
}

# ---------------------------------------------------------------------------
# 7. Event Log source
# ---------------------------------------------------------------------------
#
# The daemon logs to the Event Log (a service has no console). Registering the
# source here avoids an error entry on the first log write.

Write-Step 'Registering the Event Log source...'

if (-not [System.Diagnostics.EventLog]::SourceExists($DisplayName)) {
    New-EventLog -LogName Application -Source $DisplayName
}

# ---------------------------------------------------------------------------
# 8. Machine PATH
# ---------------------------------------------------------------------------

Write-Step 'Adding to the machine PATH...'

$machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
$entries = $machinePath -split ';' | Where-Object { $_ -ne '' }

if ($entries -notcontains $InstallDir) {
    $newPath = (@($entries) + $InstallDir) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $newPath, 'Machine')
    Write-Host "   PATH updated (open a new terminal to use 'open-turkey')."
} else {
    Write-Host '   PATH already contained the install directory.'
}

# ---------------------------------------------------------------------------
# 9. Start
# ---------------------------------------------------------------------------

Write-Step 'Starting the service...'

Start-Service -Name $ServiceName
$service = Get-Service -Name $ServiceName
$service.WaitForStatus('Running', [TimeSpan]::FromSeconds(30))

Write-Host ''
Write-Host 'Installation complete.' -ForegroundColor Green
Write-Host ''
Write-Host '  Service:  ' -NoNewline; Write-Host $ServiceName
Write-Host '  Binary:   ' -NoNewline; Write-Host $ExePath
Write-Host '  Data:     ' -NoNewline; Write-Host $DataDir
Write-Host ''
Write-Host 'Useful commands:' -ForegroundColor Cyan
Write-Host '  open-turkey gui                              (graphical interface)'
Write-Host '  open-turkey block create social-media'
Write-Host '  open-turkey block add-site social-media instagram.com'
Write-Host '  open-turkey start social-media --lock'
Write-Host '  open-turkey status'
Write-Host ''
Write-Host 'Logs:        Get-EventLog -LogName Application -Source "Open Turkey" -Newest 20'
Write-Host 'Service:     Get-Service OpenTurkey'
Write-Host 'Uninstall:   powershell -ExecutionPolicy Bypass -File uninstall.ps1'
