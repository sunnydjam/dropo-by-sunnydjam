param(
    [Parameter(Mandatory = $true)][string]$InstallerPath,
    [Parameter(Mandatory = $true)][string]$PortablePath,
    [switch]$RequireDefender,
    [switch]$RequireSignature,
    [switch]$ProjectSigned,
    [switch]$InstallSmoke,
    [string]$PreviousInstallerPath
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
        & "$PSScriptRoot/test-windows-installed-update.ps1" -SetupPath $installer -GateRoot $gateRoot -ExpectedPayload $extract -PreviousInstallerPath $PreviousInstallerPath
    }
} finally {
    Remove-Item -LiteralPath $gateRoot -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "[GATE] Windows MOTW and Defender release gate passed." -ForegroundColor Green
