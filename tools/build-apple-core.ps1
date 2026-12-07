param(
    [Parameter(Mandatory)] [string]$OutputPath
)

$ErrorActionPreference = 'Stop'
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputPath)
$temporary = [IO.Directory]::CreateTempSubdirectory('dropo-apple-core-').FullName
try {
    $staging = & (Join-Path $PSScriptRoot 'prepare-android-xhttp-overlay.ps1') -OutputDirectory $temporary

    # Bind creates its own Go module for each slice. Materialize the verified
    # overlay in the isolated source so all generated modules see the same files.
    $xraySource = Join-Path $temporary 'xray-apple'
    Copy-Item -LiteralPath $staging.ModuleDirectory -Destination $xraySource -Recurse
    $overlay = Get-Content -LiteralPath $staging.Path -Raw | ConvertFrom-Json -AsHashtable
    foreach ($entry in $overlay.Replace.GetEnumerator()) {
        $relativePath = [IO.Path]::GetRelativePath($staging.ModuleDirectory, $entry.Key)
        Copy-Item -LiteralPath $entry.Value -Destination (Join-Path $xraySource $relativePath) -Force
    }

    Push-Location $staging.BindingDirectory
    try {
        & go mod edit "-replace=github.com/xtls/xray-core=$xraySource"
        if ($LASTEXITCODE -ne 0) { throw 'Unable to configure the Apple XHTTP source.' }
        & gomobile bind '-target=ios/arm64,iossimulator/arm64,macos/arm64,macos/amd64' `
            '-iosversion=15.0' '-macosversion=13.0' `
            '-tags=with_quic,with_utls,with_clash_api,badlinkname,tfogo_checklinkname0' `
            '-ldflags=-checklinkname=0' "-o=$output" .
        if ($LASTEXITCODE -ne 0) { throw 'Unable to build the Apple core XCFramework.' }
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item -LiteralPath $temporary -Recurse -Force
}
