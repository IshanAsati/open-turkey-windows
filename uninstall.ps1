<#
.SYNOPSIS
    Removes Open Turkey from Windows.

.DESCRIPTION
    Stops and removes the service, clears the blocking layers (hosts file,
    firewall rules and browser policies), removes the binary and the PATH entry.

    The order matters: the layers must be cleared while the binary is STILL
    installed, because it is the component that knows how to undo its own
    changes. Deleting the .exe first would leave the user with sites blocked
    forever and no tool to reverse it.

.PARAMETER PurgeData
    Also deletes the database in ProgramData. Without this flag the blocks are
    preserved, which is what you want before a reinstall.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File uninstall.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File uninstall.ps1 -PurgeData
#>
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [switch]$PurgeData
)

$ErrorActionPreference = 'Stop'

$ServiceName = 'OpenTurkey'
$DisplayName = 'Open Turkey'

$InstallDir = Join-Path $env:ProgramFiles 'open-turkey'
$ExePath    = Join-Path $InstallDir 'open-turkey.exe'
$DataDir    = Join-Path $env:ProgramData 'open-turkey'

function Write-Step {
    param([string]$Message)
    Write-Host ">> $Message" -ForegroundColor Cyan
}

Write-Step 'Open Turkey - uninstall'

# ---------------------------------------------------------------------------
# 1. Stop and remove the service
# ---------------------------------------------------------------------------
#
# The service must stop FIRST: while it runs it re-applies the layers every 5
# seconds and would undo the cleanup performed in step 2.

$service = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue

if ($service) {
    Write-Step 'Stopping the service...'

    if ($service.Status -ne 'Stopped') {
        Stop-Service -Name $ServiceName -Force
        $service.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))
    }

    Write-Step 'Removing the service...'
    & sc.exe delete $ServiceName | Out-Null
} else {
    Write-Host '   Service not found (already removed).'
}

# ---------------------------------------------------------------------------
# 2. Clear the blocking layers
# ---------------------------------------------------------------------------
#
# Uses the binary itself, which is the source of truth for what it wrote. This
# step is essential: without it the hosts file would keep pointing domains at
# 0.0.0.0 and the browser policies would stay active.

if (Test-Path $ExePath) {
    Write-Step 'Removing the blocking layers (hosts, firewall, browsers)...'

    # --force is the unattended path: an interactive typing challenge would
    # make a scripted uninstall impossible. It must still be explicit, so a
    # casual user cannot reach it by accident.
    & $ExePath cleanup --force

    if ($LASTEXITCODE -ne 0) {
        Write-Warning "The cleanup command returned $LASTEXITCODE. Check the hosts file and the firewall rules manually."
    }
} else {
    Write-Warning "Binary not found at $ExePath - the blocking layers may still be applied."
    Write-Warning 'Manually remove the "# BEGIN OPEN-TURKEY" section from C:\Windows\System32\drivers\etc\hosts.'
}

# ---------------------------------------------------------------------------
# 3. Remove from PATH
# ---------------------------------------------------------------------------

Write-Step 'Removing from the PATH...'

$machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
$before = $machinePath -split ';' | Where-Object { $_ -ne '' }
$after = $before | Where-Object { $_ -ne $InstallDir }

if ($after.Count -ne $before.Count) {
    [Environment]::SetEnvironmentVariable('Path', ($after -join ';'), 'Machine')
    Write-Host '   PATH updated.'
} else {
    Write-Host '   PATH was already clean.'
}

# ---------------------------------------------------------------------------
# 4. Remove the Event Log source
# ---------------------------------------------------------------------------

Write-Step 'Removing the Event Log source...'

if ([System.Diagnostics.EventLog]::SourceExists($DisplayName)) {
    Remove-EventLog -Source $DisplayName -ErrorAction SilentlyContinue
}

# ---------------------------------------------------------------------------
# 5. Remove the binary
# ---------------------------------------------------------------------------

Write-Step 'Removing the files...'

if (Test-Path $InstallDir) {
    Remove-Item -Path $InstallDir -Recurse -Force
}

# ---------------------------------------------------------------------------
# 6. Database
# ---------------------------------------------------------------------------

if ($PurgeData) {
    Write-Step "Deleting the data in $DataDir..."
    if (Test-Path $DataDir) {
        Remove-Item -Path $DataDir -Recurse -Force
    }
} else {
    Write-Host "   Data preserved in $DataDir (use -PurgeData to delete it)."
}

Write-Host ''
Write-Host 'Uninstall complete.' -ForegroundColor Green
