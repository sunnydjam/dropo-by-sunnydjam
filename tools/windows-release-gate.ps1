param(
    [Parameter(Mandatory = $true)][string]$InstallerPath,
    [Parameter(Mandatory = $true)][string]$PortablePath,
    [switch]$RequireDefender,
    [switch]$RequireSignature,
    [switch]$ProjectSigned,
    [switch]$InstallSmoke
)

$ErrorActionPreference = "Stop"

function Resolve-MpCmdRun {
    $candidates = @(
        (Join-Path $env:ProgramFiles "Windows Defender\MpCmdRun.exe"),
        (Get-ChildItem "$env:ProgramData\Microsoft\Windows Defender\Platform" -Directory -ErrorAction SilentlyContinue |
            Sort-Object Name -Descending |
            ForEach-Object { Join-Path $_.FullName "MpCmdRun.exe" })
    )
    return $candidates | Where-Object { $_ -and (Test-Path -LiteralPath $_ -PathType Leaf) } | Select-Object -First 1
}

function Assert-PublicationSignaturePolicy {
    param([string]$Path)
    if ($ProjectSigned) {
        if ($RequireSignature) { throw "Project signing and public trust are separate release policies." }
        & "$PSScriptRoot/verify-project-windows-signature.ps1" -Path $Path
        return
    }
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    if ($signature.SignerCertificate -and $signature.SignerCertificate.Subject -eq $signature.SignerCertificate.Issuer) {
        throw "Self-signed release artifact is forbidden: $Path"
    }
    if ($signature.Status -eq [System.Management.Automation.SignatureStatus]::Valid) {
        Write-Host "[GATE] Trusted signature: $($signature.SignerCertificate.Subject)" -ForegroundColor Green
        return
    }
    if ($RequireSignature) {
        throw "A publicly trusted Authenticode signature is required: $Path ($($signature.Status))"
    }
    if ($signature.Status -ne [System.Management.Automation.SignatureStatus]::NotSigned) {
        throw "Invalid Authenticode state: $Path ($($signature.Status))"
    }
    Write-Host "[GATE] Artifact is unsigned by publication policy." -ForegroundColor Yellow
}

function Add-MarkOfTheWeb {
    param([string]$Path, [string]$SourceUrl)
    $zone = "[ZoneTransfer]`r`nZoneId=3`r`nHostUrl=$SourceUrl`r`n"
    Set-Content -LiteralPath "$Path`:Zone.Identifier" -Value $zone -Encoding ASCII
    if (-not (Get-Item -LiteralPath $Path -Stream Zone.Identifier -ErrorAction SilentlyContinue)) {
        throw "Failed to apply Mark-of-the-Web: $Path"
    }
}

function Invoke-DefenderScan {
    param([string]$MpCmdRun, [string]$Path)

    foreach ($attempt in 1..3) {
        $output = @(& $MpCmdRun -Scan -ScanType 3 -File $Path -DisableRemediation 2>&1)
        $exitCode = $LASTEXITCODE
        $output | ForEach-Object { Write-Host $_ }
        if ($exitCode -eq 0) {
            return
        }

        $details = ($output | Out-String)
        $transientServiceFailure = $details -match '(?i)0x800106ba|0x800706be|remote procedure call failed|service.+(?:stopped|not running|unavailable)'
        if (-not $transientServiceFailure) {
            throw "Microsoft Defender rejected $Path (MpCmdRun exit $exitCode)."
        }
        if ($attempt -eq 3) {
            throw "Microsoft Defender service remained unavailable while scanning $Path after $attempt attempts (MpCmdRun exit $exitCode)."
        }

        Write-Warning "Microsoft Defender service was temporarily unavailable while scanning $Path; retrying ($attempt/3)."
        Start-Sleep -Seconds (5 * $attempt)
    }
}

function Invoke-WindowsInstallSmoke {
    param([string]$SetupPath, [string]$GateRoot, [string]$ExpectedPayload)
    $installRoot = Join-Path $GateRoot "installed"
    $setupArgs = @(
        "/VERYSILENT",
        "/SUPPRESSMSGBOXES",
        "/NORESTART",
        "/DIR=$installRoot"
    )
    foreach ($pass in 1..2) {
        $passArgs = @($setupArgs)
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
        $process = Start-Process -FilePath $SetupPath -ArgumentList $passArgs -WindowStyle Hidden -PassThru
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
        foreach ($payloadFile in Get-ChildItem -LiteralPath $ExpectedPayload -Recurse -File) {
            $relative = $payloadFile.FullName.Substring($ExpectedPayload.Length).TrimStart('\', '/')
            $installedFile = Join-Path $installRoot $relative
            if (-not (Test-Path -LiteralPath $installedFile -PathType Leaf) -or
                (Get-FileHash -LiteralPath $installedFile -Algorithm SHA256).Hash -ne
                (Get-FileHash -LiteralPath $payloadFile.FullName -Algorithm SHA256).Hash) {
                throw "Installed payload differs from the verified package after pass ${pass}: $relative"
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
}

$installer = (Resolve-Path -LiteralPath $InstallerPath).Path
$portable = (Resolve-Path -LiteralPath $PortablePath).Path
Assert-PublicationSignaturePolicy -Path $installer

$mpCmdRun = Resolve-MpCmdRun
if (-not $mpCmdRun) {
    if ($RequireDefender) {
        throw "Microsoft Defender command-line scanner was not found."
    }
    Write-Host "[GATE] Defender is unavailable; MOTW/Defender scan skipped." -ForegroundColor Yellow
    exit 0
}

$status = Get-MpComputerStatus -ErrorAction SilentlyContinue
if ($RequireDefender -and (-not $status -or -not $status.AntivirusEnabled)) {
    throw "Microsoft Defender Antivirus is not enabled on this release-gate host."
}

$gateRoot = Join-Path $env:TEMP ("dropo-release-gate-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $gateRoot | Out-Null
$gateRoot = (Get-Item -LiteralPath $gateRoot).FullName
try {
    $installerCopy = Join-Path $gateRoot (Split-Path -Leaf $installer)
    $portableCopy = Join-Path $gateRoot (Split-Path -Leaf $portable)
    Copy-Item -LiteralPath $installer -Destination $installerCopy
    Copy-Item -LiteralPath $portable -Destination $portableCopy
    Add-MarkOfTheWeb -Path $installerCopy -SourceUrl "https://github.com/sunnydjam/dropo-by-sunnydjam/releases/download/local/$([IO.Path]::GetFileName($installerCopy))"
    Add-MarkOfTheWeb -Path $portableCopy -SourceUrl "https://github.com/sunnydjam/dropo-by-sunnydjam/releases/download/local/$([IO.Path]::GetFileName($portableCopy))"

    Write-Host "[GATE] Scanning Internet-marked installer..." -ForegroundColor Cyan
    Invoke-DefenderScan -MpCmdRun $mpCmdRun -Path $installerCopy
    Write-Host "[GATE] Scanning Internet-marked portable archive..." -ForegroundColor Cyan
    Invoke-DefenderScan -MpCmdRun $mpCmdRun -Path $portableCopy

    $extract = Join-Path $gateRoot "portable"
    Expand-Archive -LiteralPath $portableCopy -DestinationPath $extract -Force
    if (Test-Path -LiteralPath (Join-Path $extract "install-mode.json")) {
        throw "Portable archive contains the installer mode marker."
    }
    foreach ($required in @(
        "dropo.exe",
        "resources\dropo-ui.exe",
        "resources\dropo-core.exe",
        "resources\runtime-manifest.json",
        "resources\bin\WinDivert64.sys"
    )) {
        if (-not (Test-Path -LiteralPath (Join-Path $extract $required) -PathType Leaf)) {
            throw "Portable archive is missing $required"
        }
    }
    if ($ProjectSigned) {
        foreach ($exe in @("dropo.exe", "resources/dropo-ui.exe", "resources/dropo-core.exe")) {
            & "$PSScriptRoot/verify-project-windows-signature.ps1" -Path (Join-Path $extract $exe)
        }
    }
    Write-Host "[GATE] Scanning extracted portable payload..." -ForegroundColor Cyan
    Invoke-DefenderScan -MpCmdRun $mpCmdRun -Path $extract
    if ($InstallSmoke) {
        Write-Host "[GATE] Exercising fresh install, in-place upgrade and uninstall..." -ForegroundColor Cyan
        # The Internet-marked copy was already scanned above. Use the original
        # byte-identical artifact for unattended execution so SmartScreen does
        # not require an interactive desktop on the CI runner.
        Invoke-WindowsInstallSmoke -SetupPath $installer -GateRoot $gateRoot -ExpectedPayload $extract
    }
} finally {
    Remove-Item -LiteralPath $gateRoot -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "[GATE] Windows MOTW and Defender release gate passed." -ForegroundColor Green
