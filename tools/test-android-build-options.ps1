$ErrorActionPreference = 'Stop'
$repositoryRoot = Split-Path $PSScriptRoot
function Read-ScriptAst([string]$RelativePath) {
    $tokens = $null
    $errors = $null
    $ast = [Management.Automation.Language.Parser]::ParseFile(
        (Join-Path $repositoryRoot $RelativePath), [ref]$tokens, [ref]$errors)
    if ($errors.Count -ne 0) { throw 'Android build script parsing failed.' }
    return $ast
}
$buildAst = Read-ScriptAst 'scripts/build/build.ps1'
$verifyAst = Read-ScriptAst 'tools/verify-android-apk.ps1'
$abiAssignments = @($verifyAst.FindAll({ param($node)
    $node -is [Management.Automation.Language.AssignmentStatementAst] -and $node.Left.Extent.Text -eq '$abis'
}, $true))
if ($abiAssignments.Count -ne 2) { throw 'APK ABI selection is missing.' }
foreach ($case in @(@('arm64', @('arm64-v8a')), @('universal', @('arm64-v8a', 'armeabi-v7a')), @('x64', @('x86_64')))) {
    $Architecture = $case[0]
    . ([ScriptBlock]::Create($abiAssignments[0].Extent.Text))
    if ($Architecture -eq 'universal') { . ([ScriptBlock]::Create($abiAssignments[1].Extent.Text)) }
    if (($abis -join ',') -cne ($case[1] -join ',')) { throw "APK native ABI contract failed: $Architecture" }
}
$androidFunction = @($buildAst.FindAll({ param($node)
    $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Build-AndroidApplication'
}, $true))
if ($androidFunction.Count -ne 1) { throw 'Android build entry point missing.' }
$body = $androidFunction[0].Extent.Text
foreach ($required in @(
    'Restore-FlutterLockedPackages -FlutterCmd $FlutterCmd -Offline:$UseCachedFlutterPackages',
    "`$androidBuildArguments += '--no-pub'", '"-ExpectedVersion", $AppVersion',
    'Get-DropoAccountBuildArguments -Endpoint $AccountEndpoint -Android'
)) {
    if (-not $body.Contains($required)) { throw 'Android build option integration missing.' }
}
$parameter = @($verifyAst.ParamBlock.Parameters | Where-Object { $_.Name.VariablePath.UserPath -eq 'ExpectedVersion' })
if ($parameter.Count -ne 1 -or -not $parameter[0].Extent.Text.Contains('ValidatePattern')) {
    throw 'APK verifier expected-version parameter missing validation.'
}
if (-not $verifyAst.Extent.Text.Contains('$version = if ($ExpectedVersion) { $ExpectedVersion } else {') -or
    -not $verifyAst.Extent.Text.Contains('version.json')) {
    throw 'APK verifier must preserve the default metadata version.'
}
$suffixAssignment = @($verifyAst.FindAll({ param($node)
    $node -is [Management.Automation.Language.AssignmentStatementAst] -and $node.Left.Extent.Text -eq '$expectedVersionName'
}, $true))
if ($suffixAssignment.Count -ne 1) { throw 'APK verifier version suffix expression missing.' }
foreach ($case in @(@('3.0.41', $false, '3.0.41'), @('3.0.42', $true, '3.0.42-preview'))) {
    $version = $case[0]
    $Preview = $case[1]
    . ([ScriptBlock]::Create($suffixAssignment[0].Extent.Text))
    if ($expectedVersionName -cne $case[2]) { throw 'APK verifier version override fixture failed.' }
}
function Get-BuildFunctionAst([string]$Name) {
    $functions = @($buildAst.FindAll({ param($node)
        $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq $Name
    }, $true))
    if ($functions.Count -ne 1) { throw "Android build function missing: $Name" }
    return $functions[0]
}

# Execute the release dependency resolver, including its failure path. A cache
# miss must stop the caller before compilation; a successful command may not
# silently rewrite the committed lockfile either.
. ([ScriptBlock]::Create((Get-BuildFunctionAst 'Restore-FlutterLockedPackages').Extent.Text))
$lockFixtureDirectory = Join-Path ([IO.Path]::GetTempPath()) ('dropo-flutter-lock-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $lockFixtureDirectory | Out-Null
$lockFixturePath = Join-Path $lockFixtureDirectory 'pubspec.lock'
$originalLock = "packages:`n  vector_math: 2.4.4`n"
$script:fixturePubCalls = @()
$script:fixturePubExit = 0
$script:fixturePubMutates = $false
function Invoke-LockedFlutterFixture {
    $script:fixturePubCalls += ,@($args)
    if ($script:fixturePubMutates) {
        [IO.File]::WriteAllText($lockFixturePath, "packages:`n  vector_math: 2.4.2`n", [Text.UTF8Encoding]::new($false))
    }
    $global:LASTEXITCODE = $script:fixturePubExit
}
Push-Location $lockFixtureDirectory
try {
    foreach ($offline in @($false, $true)) {
        [IO.File]::WriteAllText($lockFixturePath, $originalLock, [Text.UTF8Encoding]::new($false))
        Restore-FlutterLockedPackages -FlutterCmd 'Invoke-LockedFlutterFixture' -Offline:$offline
        $expected = @('pub', 'get', '--enforce-lockfile')
        if ($offline) { $expected += '--offline' }
        if (($script:fixturePubCalls[-1] -join ',') -cne ($expected -join ',')) {
            throw 'Online and offline Flutter resolution must enforce the same exact lockfile.'
        }
    }
    foreach ($case in @(
        @{ ExitCode = 1; Mutates = $false; Missing = $false; ExpectedError = 'Locked Flutter dependency resolution failed' },
        @{ ExitCode = 0; Mutates = $true; Missing = $false; ExpectedError = 'changed pubspec.lock' },
        @{ ExitCode = 0; Mutates = $false; Missing = $true; ExpectedError = 'pubspec.lock is required' }
    )) {
        [IO.File]::WriteAllText($lockFixturePath, $originalLock, [Text.UTF8Encoding]::new($false))
        if ($case.Missing) { Remove-Item -LiteralPath $lockFixturePath -Force }
        $script:fixturePubExit = $case.ExitCode
        $script:fixturePubMutates = $case.Mutates
        $compiled = $false
        $rejected = $false
        try {
            Restore-FlutterLockedPackages -FlutterCmd 'Invoke-LockedFlutterFixture' -Offline
            $compiled = $true
        } catch {
            if (-not $_.Exception.Message.Contains($case.ExpectedError)) { throw }
            $rejected = $true
        }
        if (-not $rejected -or $compiled) { throw 'Unreproducible Flutter dependencies reached compilation.' }
    }
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $lockFixturePath -PathType Leaf) { Remove-Item -LiteralPath $lockFixturePath -Force }
    Remove-Item -LiteralPath $lockFixtureDirectory -Force
    $global:LASTEXITCODE = 0
}
foreach ($case in @(
    @{ Name = 'Build-Application'; Arguments = '$flutterBuildArguments' },
    @{ Name = 'Build-AndroidApplication'; Arguments = '$androidBuildArguments' },
    @{ Name = 'Build-AndroidAppBundle'; Arguments = '$androidBundleArguments' }
)) {
    $entry = (Get-BuildFunctionAst $case.Name).Extent.Text
    $restore = $entry.IndexOf('Restore-FlutterLockedPackages -FlutterCmd $FlutterCmd -Offline:$UseCachedFlutterPackages')
    $compile = $entry.IndexOf('& $FlutterCmd @' + $case.Arguments.Substring(1))
    $noPubPattern = [regex]::Escape($case.Arguments) + '\s*\+=\s*["'']--no-pub["'']'
    if ($restore -lt 0 -or $compile -le $restore -or $entry -notmatch $noPubPattern) {
        throw "Every release build must restore locked dependencies before compiling with --no-pub: $($case.Name)"
    }
}
foreach ($name in @('Get-DropoAccountBuildArguments', 'Get-DropoAndroidBundleBuildArguments', 'Get-AndroidBuildNumber', 'Write-DropoAndroidBuildMetadata')) {
    . ([ScriptBlock]::Create((Get-BuildFunctionAst $name).Extent.Text))
}
$bridgeBody = (Get-BuildFunctionAst 'Build-AndroidBridgeAAR').Extent.Text
if (-not $bridgeBody.Contains('-GoWorkingDirectory $xhttpOverlay.BindingDirectory')) {
    throw 'Android bridge fingerprint must use the actual gomobile binding module toolchain.'
}
if (@($buildAst.ParamBlock.Parameters | Where-Object { $_.Name.VariablePath.UserPath -eq 'AndroidBundle' }).Count -ne 1) {
    throw 'Explicit AndroidBundle build option missing.'
}
$bundleArguments = @(Get-DropoAndroidBundleBuildArguments -AppVersion '3.0.47' -BuildNumber 30047 -Endpoint 'https://accounts.example.com')
$expectedBundleArguments = @(
    'build', 'appbundle', '--release',
    '--target-platform', 'android-arm,android-arm64',
    '--build-name', '3.0.47', '--build-number', '30047',
    '--dart-define', 'DROPO_APP_VERSION=3.0.47',
    '--dart-define', 'DROPO_PLAY_DISTRIBUTION=true',
    '--dart-define', 'DROPO_PURCHASES_ENABLED=false',
    '--dart-define', 'DROPO_ACCOUNT_ENDPOINT=https://accounts.example.com'
)
if (($bundleArguments -join "`n") -cne ($expectedBundleArguments -join "`n")) {
    throw 'Google Play bundle command fixture failed (release, ABI, version or account/channel define).'
}
$androidAccountDefine = 'DROPO_ACCOUNT_ENDPOINT=https://api.droponevedimka.ru'
if ((Get-DropoAccountBuildArguments -Endpoint 'https://dropo.fun' -Android) -cnotcontains $androidAccountDefine -or
    (Get-DropoAndroidBundleBuildArguments -AppVersion '4.0.37' -BuildNumber 40037 -Endpoint 'https://dropo.fun') -cnotcontains $androidAccountDefine -or
    (Get-DropoAccountBuildArguments -Endpoint 'https://dropo.fun') -cnotcontains 'DROPO_ACCOUNT_ENDPOINT=https://dropo.fun') {
    throw 'Android APK and AAB must use the canonical API for the public Dropo origin.'
}
if ($bundleArguments -contains '--profile' -or $bundleArguments -contains '--debug') {
    throw 'Google Play bundles must never use profile/debug signing.'
}
$bundleBody = (Get-BuildFunctionAst 'Build-AndroidAppBundle').Extent.Text
foreach ($required in @(
    "tools\prepare-android-bundletool.ps1') -Download", 'Build-AndroidBridgeAAR',
    "tools\verify-android-aab.ps1'", "'-BundletoolPath', `$bundletool.Path",
    'Get-DropoAndroidBundleBuildArguments',
    'Restore-FlutterLockedPackages -FlutterCmd $FlutterCmd -Offline:$UseCachedFlutterPackages',
    "`$androidBundleArguments += '--no-pub'",
    'Write-DropoAndroidBuildMetadata', "-Channel 'play'",
    "-Channel 'play' -PackageName 'com.dropo.myapp'",
    "tools\archive-android-aab.ps1') -ReleaseFolder `$VersionDir", 'if (-not $SourceDirty)',
    'build\app\outputs\bundle\release\app-release.aab'
)) {
    if (-not $bundleBody.Contains($required)) { throw "Google Play bundle integration missing: $required" }
}
foreach ($required in @(
    'DROPO_PLAY_DISTRIBUTION=false', 'Write-DropoAndroidBuildMetadata'
)) {
    if (-not $body.Contains($required)) { throw "APK channel isolation missing: $required" }
}
if ($bundleBody.Contains('ORG_GRADLE_PROJECT_dropoPlayDistribution') -or
    $body.Contains('ORG_GRADLE_PROJECT_dropoPlayDistribution')) {
    throw 'Distribution must use the same explicit Flutter Dart define, never an environment-only Gradle selector.'
}
$gradleSource = Get-Content -LiteralPath (Join-Path $repositoryRoot 'flutter_app/android/app/build.gradle.kts') -Raw
foreach ($required in @(
    'dropoDistributionDefine(gradle.startParameter.projectProperties["dart-defines"])',
    'gradle.startParameter.projectProperties["dropoPlayDistribution"]',
    'explicitPlayDistribution != dartPlayDistribution', 'dartPlayDistribution ?: false',
    'playBundleRequested && dartPlayDistribution != true', 'Base64.getDecoder()',
    'CodingErrorAction.REPORT', 'selected != null'
    'applicationId = if (playDistribution) "com.dropo.myapp" else "in.droponevedimka.dropo"',
    'namespace = "in.droponevedimka.dropo"', 'applicationIdSuffix = ".preview"'
)) {
    if (-not $gradleSource.Contains($required)) { throw "Native/Dart distribution consistency missing: $required" }
}
if ($gradleSource.Contains('findProperty("dropoPlayDistribution")')) {
    throw 'Native channel must not read a daemon/environment-backed distribution property.'
}

# Execute the actual ABI-selection expression with both artifact combinations,
# without importing the full build script or invoking native build/runtime code.
$targetAssignment = @($buildAst.FindAll({ param($node)
    $node -is [Management.Automation.Language.AssignmentStatementAst] -and
        $node.Left.Extent.Text -eq '$AndroidGoMobileTarget'
}, $true))
if ($targetAssignment.Count -ne 1) { throw 'Android bridge ABI selector missing.' }
foreach ($case in @(
    @{ Bundle = $false; Architecture = 'arm64'; Target = 'android/arm64' },
    @{ Bundle = $false; Architecture = 'universal'; Target = 'android/arm,android/arm64' },
    @{ Bundle = $true; Architecture = 'arm64'; Target = 'android/arm,android/arm64' },
    @{ Bundle = $true; Architecture = 'universal'; Target = 'android/arm,android/arm64' }
)) {
    $willBuildAndroidBundle = $case.Bundle
    $AndroidArchitecture = $case.Architecture
    . ([ScriptBlock]::Create($targetAssignment[0].Extent.Text))
    if ($AndroidGoMobileTarget -cne $case.Target) { throw 'Google Play bundle ABI coverage fixture failed.' }
}
$windowsAssignment = @($buildAst.FindAll({ param($node)
    $node -is [Management.Automation.Language.AssignmentStatementAst] -and
        $node.Left.Extent.Text -eq '$willBuildWindows'
}, $true))
if ($windowsAssignment.Count -ne 1) { throw 'Windows build selection missing.' }
$Build = $Flutter = $AppOnly = $All = $Portable = $Android = $Clean = $false
$AndroidBundle = $true
. ([ScriptBlock]::Create($windowsAssignment[0].Extent.Text))
if ($willBuildWindows) { throw 'AAB-only build must not implicitly build or package Windows.' }

$mainDispatch = @($buildAst.EndBlock.Statements | Where-Object {
    $_ -is [Management.Automation.Language.IfStatementAst] -and $_.Extent.Text.StartsWith('if ($AppOnly)')
})
if ($mainDispatch.Count -ne 1) { throw 'Combined artifact dispatch missing.' }
function Build-Application { $script:windowsCalls++ }
function Build-AndroidApplication { $script:apkCalls++ }
function Build-AndroidAppBundle { $script:bundleCalls++ }
function Create-Portable { $script:portableCalls++ }
foreach ($case in @(
    @{ Bundle = $true; Apk = $false; Windows = $false; AllArtifacts = $false; AppOnlyBuild = $false; Expected = '0,0,1,0' },
    @{ Bundle = $true; Apk = $true; Windows = $false; AllArtifacts = $false; AppOnlyBuild = $false; Expected = '0,1,1,0' },
    @{ Bundle = $true; Apk = $false; Windows = $true; AllArtifacts = $false; AppOnlyBuild = $false; Expected = '1,0,1,0' },
    @{ Bundle = $true; Apk = $true; Windows = $false; AllArtifacts = $true; AppOnlyBuild = $false; Expected = '1,1,1,0' },
    @{ Bundle = $true; Apk = $true; Windows = $false; AllArtifacts = $true; AppOnlyBuild = $true; Expected = '1,1,1,0' }
)) {
    $AndroidBundle = $case.Bundle
    $Android = $case.Apk
    $Build = $case.Windows
    $All = $case.AllArtifacts
    $AppOnly = $case.AppOnlyBuild
    $Flutter = $Portable = $false
    $script:windowsCalls = $script:apkCalls = $script:bundleCalls = $script:portableCalls = 0
    . ([ScriptBlock]::Create($mainDispatch[0].Extent.Text))
    $observed = @($script:windowsCalls, $script:apkCalls, $script:bundleCalls, $script:portableCalls) -join ','
    if ($observed -cne $case.Expected) { throw 'Combined Windows/APK/AAB dispatch fixture failed.' }
}

$AppVersion = '3.0.47'
$SourceRevision = 'a' * 40
$SourceDirty = $true
$fixtureDirectory = Join-Path ([IO.Path]::GetTempPath()) ('dropo-build-metadata-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $fixtureDirectory | Out-Null
$artifactPath = Join-Path $fixtureDirectory 'dropo-Android-Play-universal.aab'
$metadataPath = "$artifactPath.build.json"
$bridgeFixturePath = Join-Path $fixtureDirectory 'cache-fixture.go'
try {
    [IO.File]::WriteAllText($bridgeFixturePath, 'package fixture', [Text.UTF8Encoding]::new($false))
    # Same sources and target, different resolved compiler: never reuse an AAR
    # built before a Go security update. No real compiler or native build runs.
    & {
        . ([ScriptBlock]::Create((Get-BuildFunctionAst 'Get-AndroidBridgeFingerprint').Extent.Text))
        $ScriptRoot = $repositoryRoot
        $SingBoxVersion = 'fixture'
        $AndroidGoMobileTarget = 'android/arm,android/arm64'
        $AndroidBridgeTags = 'fixture'
        $fixtureGoExitCode = 0
        $fixtureGoOutput = 'go1.26.9'
        function go {
            if (($args -join ' ') -cne 'env GOVERSION' -or
                (Get-Location).Path -cne $fixtureDirectory) {
                throw 'Go version must be resolved in the exact binding directory.'
            }
            $global:LASTEXITCODE = $fixtureGoExitCode
            $fixtureGoOutput
        }
        $fingerprintArguments = @{
            BridgeDir = $fixtureDirectory
            CoreDir = $fixtureDirectory
            GoWorkingDirectory = $fixtureDirectory
        }
        $dns = New-Item -ItemType Directory -Path (Join-Path $fixtureDirectory 'dnsmemory')
        $catalog = Join-Path $dns.FullName 'catalog.json'
        [IO.File]::WriteAllText($catalog, '{"revision":1}')
        $firstCatalog = Get-AndroidBridgeFingerprint @fingerprintArguments
        [IO.File]::WriteAllText($catalog, '{"revision":2}')
        if ($firstCatalog -ceq (Get-AndroidBridgeFingerprint @fingerprintArguments)) {
            throw 'An updated DNS catalog must invalidate the Android bridge cache.'
        }
        $older = Get-AndroidBridgeFingerprint @fingerprintArguments
        if ($older -cne (Get-AndroidBridgeFingerprint @fingerprintArguments)) {
            throw 'Unchanged Android bridge inputs must have a stable fingerprint.'
        }
        $fixtureGoOutput = 'go1.26.10'
        $updated = Get-AndroidBridgeFingerprint @fingerprintArguments
        if ($older -ceq $updated) { throw 'A Go toolchain update reused the vulnerable Android AAR fingerprint.' }
        foreach ($case in @(
            @{ Output = 'go1.26.10'; ExitCode = 1 },
            @{ Output = @(); ExitCode = 0 },
            @{ Output = @('go1.26.10', 'unexpected'); ExitCode = 0 },
            @{ Output = 'devel go1.27'; ExitCode = 0 },
            @{ Output = 'go1.27rc1'; ExitCode = 0 }
        )) {
            $fixtureGoOutput = $case.Output
            $fixtureGoExitCode = $case.ExitCode
            $previousDirectory = (Get-Location).Path
            $rejected = $false
            try { $null = Get-AndroidBridgeFingerprint @fingerprintArguments } catch {
                if ($_.Exception.Message -notmatch 'Cannot determine|stable, identifiable') { throw }
                $rejected = $true
            }
            if (-not $rejected -or (Get-Location).Path -cne $previousDirectory) {
                throw 'Failed or ambiguous Android Go toolchain detection must fail closed and restore location.'
            }
        }
        $global:LASTEXITCODE = 0
    }
    Write-DropoAndroidBuildMetadata -ArtifactPath $artifactPath -ArtifactSHA256 ('b' * 64) `
        -Channel 'play' -PackageName 'com.dropo.myapp' -Architecture 'universal'
    $metadata = Get-Content -LiteralPath $metadataPath -Raw | ConvertFrom-Json
    if ($metadata.artifactName -cne 'dropo-Android-Play-universal.aab' -or
        $metadata.sourceRevision -cne $SourceRevision -or -not $metadata.sourceDirty -or
        $metadata.sha256 -cne ('b' * 64) -or $metadata.channel -cne 'play' -or
        $metadata.packageName -cne 'com.dropo.myapp' -or
        $metadata.version -cne '3.0.47' -or $metadata.versionCode -ne 30047 -or
        $metadata.architecture -cne 'universal') {
        throw 'Android artifact metadata provenance fixture failed.'
    }
} finally {
    if (Test-Path -LiteralPath $metadataPath -PathType Leaf) { Remove-Item -LiteralPath $metadataPath -Force }
    if (Test-Path -LiteralPath $bridgeFixturePath -PathType Leaf) { Remove-Item -LiteralPath $bridgeFixturePath -Force }
    $fixtureDns = Join-Path $fixtureDirectory 'dnsmemory'
    if (Test-Path -LiteralPath $fixtureDns -PathType Container) {
        Remove-Item -LiteralPath (Join-Path $fixtureDns 'catalog.json') -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath $fixtureDns -Force
    }
    Remove-Item -LiteralPath $fixtureDirectory -Force
}
Write-Host 'Android build options passed (locked online/offline Flutter packages, APK channel isolation, release AAB, ARM32/ARM64, Go toolchain cache invalidation, exact metadata and combined artifact dispatch).'
