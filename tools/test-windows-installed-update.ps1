param(
    [Parameter(Mandatory = $true)][string]$SetupPath,
    [Parameter(Mandatory = $true)][string]$GateRoot,
    [Parameter(Mandatory = $true)][string]$ExpectedPayload,
    [string]$PreviousInstallerPath
)
$ErrorActionPreference = "Stop"

$installRoot = Join-Path $GateRoot "installed"
$setupArgs = @(
    "/VERYSILENT",
    "/SUPPRESSMSGBOXES",
    "/NORESTART",
    "/DIR=$installRoot"
)
foreach ($pass in 1..2) {
    $passArgs = @($setupArgs)
    if ($pass -eq 2 -and $PreviousInstallerPath) {
        # Released 4.0.13/14 clients show installer progress. The default
        # same-build smoke retains the older unattended updater arguments.
        $passArgs = @('/SILENT', '/SP-', '/NORESTART', "/DIR=$installRoot")
    }
    $setupLog = Join-Path $GateRoot "installer-pass-$pass.log"
    $passArgs += "/LOG=$setupLog"
    if ($pass -eq 1) {
        $passArgs += "/TASKS=autostart,backgroundcore"
    } else {
        # Exercise the actual installed updater, including clients released
        # before the relaunch fix. A plain silent reinstall is not this path.
        $passArgs += @("--from-update", "/CLOSEAPPLICATIONS")
        # DownloadAndInstallUpdate stops the VPN and exits the headless core
        # before payload replacement. Restart Manager cannot reliably close
        # a headless Go core. Reproduce that authenticated hand-off, while
        # deliberately retaining the mapped old UI to test the DLL failure.
        $expectedCorePath = (Get-Item -LiteralPath (Join-Path $installRoot 'resources\dropo-core.exe')).FullName
        $coreDeadline = (Get-Date).AddSeconds(20)
        do {
            $coreOwners = @(Get-Process -Name 'dropo-core' -ErrorAction SilentlyContinue |
                Where-Object { $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq $expectedCorePath })
            $bridgeOwners = @(Get-NetTCPConnection -LocalPort 17890 -State Listen -ErrorAction SilentlyContinue |
                Where-Object { $_.OwningProcess -in $coreOwners.Id })
            if ($bridgeOwners.Count -gt 0) { break }
            Start-Sleep -Milliseconds 250
        } while ((Get-Date) -lt $coreDeadline)
        if ($coreOwners.Count -ne 1 -or $bridgeOwners.Count -eq 0) {
            throw 'The test installation does not own the updater bridge.'
        }
        $updateHeaders = @{ 'X-Dropo-Token' = (Get-Content -LiteralPath (Join-Path $env:LOCALAPPDATA 'dropo\bridge-token') -Raw).Trim() }
        $null = Invoke-RestMethod -Uri 'http://127.0.0.1:17890/api/quit' -Method Post -Headers $updateHeaders -TimeoutSec 15
        try {
            $null = Invoke-RestMethod -Uri 'http://127.0.0.1:17890/api/quit/finalize' -Method Post -Headers $updateHeaders -TimeoutSec 10
        } catch {
            # FinalizeQuit may close the socket before its response flushes;
            # the process-exit assertion below is authoritative.
            Write-Host '[GATE] Core finalize closed its bridge connection.'
        }
        $updateHeaders = $null
        if (-not $coreOwners[0].WaitForExit(10000)) {
            throw 'The updater core did not exit after graceful shutdown.'
        }
        $oldUI = @(Get-Process -Name 'dropo-ui' -ErrorAction SilentlyContinue |
            Where-Object { $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq
                (Get-Item -LiteralPath (Join-Path $installRoot 'resources\dropo-ui.exe')).FullName })
        if ($oldUI.Count -ne 1) { throw 'The mapped old Flutter UI must remain alive for the upgrade regression.' }
        Write-Host '[GATE] Core hand-off completed; old Flutter UI remains mapped for the upgrade regression.'
    }
    # Start-Process -Wait waits for descendants too, including the reopened
    # UI that must stay alive. Wait only for Setup itself, with a time limit.
    $passInstaller = if ($pass -eq 1 -and $PreviousInstallerPath) { $PreviousInstallerPath } else { $SetupPath }
    $process = Start-Process -FilePath $passInstaller -ArgumentList $passArgs -WindowStyle Hidden -PassThru
    if (-not $process.WaitForExit(180000)) {
        Get-Content -LiteralPath $setupLog -Tail 100 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
        Get-Process -Name 'dropo', 'dropo-ui', 'dropo-core' -ErrorAction SilentlyContinue |
            Select-Object Id, Path, MainWindowTitle | Format-List | Out-String | Write-Host
        throw "Installer smoke pass $pass did not exit within 180 seconds."
    }
    if ($process.ExitCode -ne 0) {
        Get-Content -LiteralPath $setupLog -Tail 100 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
        throw "Installer smoke pass $pass failed with exit code $($process.ExitCode)."
    }
    foreach ($required in @(
        "dropo.exe",
        "install-mode.json",
        "resources\dropo-ui.exe",
        "resources\dropo-core.exe"
    )) {
        if (-not (Test-Path -LiteralPath (Join-Path $installRoot $required) -PathType Leaf)) {
            throw "Installed application is missing $required after pass $pass."
        }
    }
    # Version resources and a visible runner are insufficient: a failed
    # upgrade can leave an old app.so/assets beside a new dropo-ui.exe.
    if ($pass -eq 2 -or -not $PreviousInstallerPath) {
        foreach ($payloadFile in Get-ChildItem -LiteralPath $ExpectedPayload -Recurse -File) {
            $relative = $payloadFile.FullName.Substring($ExpectedPayload.Length).TrimStart('\', '/')
            $installedFile = Join-Path $installRoot $relative
            if (-not (Test-Path -LiteralPath $installedFile -PathType Leaf) -or
                (Get-FileHash -LiteralPath $installedFile -Algorithm SHA256).Hash -ne
                (Get-FileHash -LiteralPath $payloadFile.FullName -Algorithm SHA256).Hash) {
                throw "Installed payload differs from the verified package after pass ${pass}: $relative"
            }
        }
    }
    if ($pass -eq 1) {
        # Keep the real Flutter engine and AOT mapped during the upgrade.
        # The former test upgraded an idle installation, missing locked DLLs.
        Start-Process -FilePath (Join-Path $installRoot 'dropo.exe') -WorkingDirectory $installRoot -WindowStyle Hidden
        $readyDeadline = (Get-Date).AddSeconds(45)
        do {
            $mappedUI = @(Get-Process -Name 'dropo-ui' -ErrorAction SilentlyContinue |
                Where-Object { $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq
                    (Get-Item -LiteralPath (Join-Path $installRoot 'resources\dropo-ui.exe')).FullName })
            if ($mappedUI.Count -eq 1 -and $mappedUI[0].MainWindowHandle -ne [IntPtr]::Zero) { break }
            Start-Sleep -Milliseconds 500
        } while ((Get-Date) -lt $readyDeadline)
        if ($mappedUI.Count -ne 1 -or $mappedUI[0].MainWindowHandle -eq [IntPtr]::Zero) {
            throw 'Could not start the installed UI before the in-place upgrade test.'
        }
    }
}

# GetFullPath/Resolve-Path do not expand 8.3 aliases (RUNNER~1). The
# process image path can use the long name even when /DIR used the alias.
$expectedUI = (Get-Item -LiteralPath (Join-Path $installRoot "resources\dropo-ui.exe")).FullName
Write-Host "[GATE] Waiting for updated UI: $expectedUI"
$deadline = (Get-Date).AddSeconds(45)
$visibleUI = $null
do {
    $uiProcesses = @(Get-Process -Name "dropo-ui" -ErrorAction SilentlyContinue |
        Where-Object {
            $_.Path -and [string]::Equals(
                (Get-Item -LiteralPath $_.Path -ErrorAction SilentlyContinue).FullName,
                $expectedUI, [StringComparison]::OrdinalIgnoreCase)
        })
    if ($uiProcesses.Count -gt 1) { throw "Silent update opened duplicate UI processes." }
    if ($uiProcesses.Count -eq 1) {
        $uiProcesses[0].Refresh()
        if ($uiProcesses[0].MainWindowHandle -ne [IntPtr]::Zero) {
            $visibleUI = $uiProcesses[0]
            break
        }
    }
    Start-Sleep -Milliseconds 500
} while ((Get-Date) -lt $deadline)
if (-not $visibleUI) {
    Get-Process -Name "dropo", "dropo-ui", "dropo-core" -ErrorAction SilentlyContinue |
        Select-Object Id, Path, SessionId, MainWindowHandle, MainWindowTitle |
        Format-List | Out-String | Write-Host
    Get-Content -LiteralPath $setupLog -Tail 60 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    throw "Silent update did not reopen the installed UI window within 45 seconds."
}
Write-Host "[GATE] Silent update reopened one visible installed UI (PID $($visibleUI.Id))." -ForegroundColor Green

$build = (Get-Content -LiteralPath (Join-Path $ExpectedPayload 'resources\dropo-build-provenance.json') -Raw |
    ConvertFrom-Json).predicate.buildDefinition
$expectedCore = (Get-Item -LiteralPath (Join-Path $installRoot 'resources\dropo-core.exe')).FullName
$deadline = (Get-Date).AddSeconds(45)
do {
    $core = @(Get-Process dropo-core -ErrorAction SilentlyContinue | Where-Object {
        $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq $expectedCore })
    $owners = @(Get-NetTCPConnection -LocalPort 17890 -State Listen -ErrorAction SilentlyContinue)
    $info = $null
    if ($core.Count -eq 1 -and $owners.OwningProcess -contains $core[0].Id) {
        try { $info = Invoke-RestMethod 'http://127.0.0.1:17890/api/info' -TimeoutSec 2 } catch {}
    }
    if ($info.bridge -ceq 'dropo-core' -and $info.version.version -ceq $build.externalParameters.version -and
        $info.version.buildHash -ceq $build.internalParameters.buildHash) { break }
    Start-Sleep -Milliseconds 250
} while ((Get-Date) -lt $deadline)
if (-not $info -or $info.bridge -cne 'dropo-core' -or $info.version.version -cne $build.externalParameters.version -or
    $info.version.buildHash -cne $build.internalParameters.buildHash) { throw 'Updated UI has no matching installed core.' }

$trayHeaders = @{ 'X-Dropo-Token' = (Get-Content -LiteralPath (Join-Path $env:LOCALAPPDATA 'dropo\bridge-token') -Raw).Trim() }
$null = Invoke-RestMethod 'http://127.0.0.1:17890/api/call' -Method Post -Headers $trayHeaders -ContentType 'application/json' -Body '{"method":"HideWindow","args":[]}'
$visibleUI.Refresh()
if ($visibleUI.MainWindowHandle -ne [IntPtr]::Zero) { throw 'Updated window did not hide in the tray.' }
$launcher = Join-Path $installRoot 'dropo.exe'
$clicks = @(1..2 | ForEach-Object { Start-Process -FilePath $launcher -WorkingDirectory $installRoot -WindowStyle Hidden -PassThru })
foreach ($click in $clicks) {
    if (-not $click.WaitForExit(10000) -or $click.ExitCode -ne 0) {
        $duplicates = @(Get-Process dropo-ui -ErrorAction SilentlyContinue | Where-Object { $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq $expectedUI })
        throw "Shortcut launcher did not hand off the UI. Installed UI processes: $($duplicates.Count)."
    }
}
$restoredAt = $null
$deadline = (Get-Date).AddSeconds(10)
do {
    $windows = @(Get-Process dropo-ui -ErrorAction SilentlyContinue | Where-Object {
        $_.Path -and (Get-Item -LiteralPath $_.Path).FullName -eq $expectedUI })
    if ($windows.Count -eq 1 -and $windows[0].Id -eq $visibleUI.Id -and $windows[0].MainWindowHandle -ne [IntPtr]::Zero) {
        if ($null -eq $restoredAt) { $restoredAt = Get-Date }
        if (((Get-Date) - $restoredAt).TotalSeconds -ge 1) { break }
    } else { $restoredAt = $null }
    Start-Sleep -Milliseconds 250
} while ((Get-Date) -lt $deadline)
if ($null -eq $restoredAt -or ((Get-Date) - $restoredAt).TotalSeconds -lt 1 -or $core[0].HasExited) {
    throw 'Opening the shortcut twice did not restore the original window.'
}
Write-Host "[GATE] Matching core $($info.version.buildHash) and same UI restored after two shortcut clicks."

$runCommand = (Get-ItemProperty -LiteralPath "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" -Name "dropo" -ErrorAction SilentlyContinue).dropo
$runMatch = [regex]::Match([string]$runCommand, '^(?:"([^"]+)"|(\S+))\s+--autostart$')
$runLauncher = if ($runMatch.Groups[1].Success) { $runMatch.Groups[1].Value } else { $runMatch.Groups[2].Value }
$expectedLauncher = (Get-Item -LiteralPath (Join-Path $installRoot 'dropo.exe')).FullName
# The running core normalizes an inherited RUNNER~1 install path to its
# long form. Compare resolved launcher identity, not a substring spelling.
if (-not $runMatch.Success -or -not (Test-Path -LiteralPath $runLauncher -PathType Leaf) -or
    -not [string]::Equals((Get-Item -LiteralPath $runLauncher).FullName, $expectedLauncher,
        [StringComparison]::OrdinalIgnoreCase)) {
    throw "Unexpected per-user UI autostart entry: '$runCommand'; expected launcher '$expectedLauncher'."
}
$scheduledTask = Get-ScheduledTask -TaskName "dropo-background-core" -ErrorAction SilentlyContinue
if (-not $scheduledTask) {
    throw "Installer did not configure the selected background-core task."
}
$expectedCore = [IO.Path]::GetFullPath((Join-Path $installRoot "resources\dropo-core.exe"))
$taskAction = @($scheduledTask.Actions) | Select-Object -First 1
$actualCore = ([string]$taskAction.Execute).Trim('"')
if (-not $taskAction -or
    -not [string]::Equals([IO.Path]::GetFullPath($actualCore), $expectedCore, [StringComparison]::OrdinalIgnoreCase) -or
    [string]$taskAction.Arguments -ne "--listen 127.0.0.1:17890 --no-tray") {
    throw "Installer configured an unexpected background-core action."
}
if ([string]$scheduledTask.Principal.RunLevel -ne "Highest") {
    throw "Installer did not configure the background-core task with the highest run level."
}

$uninstaller = Join-Path $installRoot "unins000.exe"
if (-not (Test-Path -LiteralPath $uninstaller -PathType Leaf)) {
    throw "Installer did not create an uninstaller."
}
$uninstallLog = Join-Path $GateRoot 'uninstall.log'
$process = Start-Process -FilePath $uninstaller -ArgumentList @("/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/LOG=`"$uninstallLog`"") -WindowStyle Hidden -Wait -PassThru
if ($process.ExitCode -ne 0) {
    Get-Content -LiteralPath $uninstallLog -Tail 60 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    throw "Uninstaller smoke failed with exit code $($process.ExitCode)."
}
$runCommand = (Get-ItemProperty -LiteralPath "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" -Name "dropo" -ErrorAction SilentlyContinue).dropo
if (-not [string]::IsNullOrWhiteSpace([string]$runCommand)) {
    Get-Content -LiteralPath $uninstallLog -Tail 60 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    throw "Uninstaller left the dropo UI autostart entry behind."
}
if (Get-ScheduledTask -TaskName "dropo-background-core" -ErrorAction SilentlyContinue) {
    Get-Content -LiteralPath $uninstallLog -Tail 60 -ErrorAction SilentlyContinue | ForEach-Object { Write-Host $_ }
    throw "Uninstaller left the background-core task behind."
}
Write-Host '[GATE] Uninstall cleared UI autostart and the background-core task.' -ForegroundColor Green
