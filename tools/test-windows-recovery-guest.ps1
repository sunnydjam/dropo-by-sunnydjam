# PowerShell Direct guest entry. The host supplies the compiled Go test PE
# and the locked sing-box PE in the fixture archive.
param([Parameter(Mandatory)][string]$Root,[Parameter(Mandatory)][string]$SHA256)
$ErrorActionPreference = 'Stop'
$marker = Get-Content -LiteralPath 'C:\ProgramData\DropoLab\isolation.json' -Raw | ConvertFrom-Json
if ($env:COMPUTERNAME -ne 'DROPO-LAB' -or !$marker.guestOnly -or $marker.platform -ne 'hyper-v' -or
    (Split-Path -Parent $Root) -cne 'C:\DropoLab' -or (Split-Path -Leaf $Root) -notmatch '^independent-router-[a-f0-9]{32}$') {
    throw 'Dedicated Dropo Hyper-V guest required.'
}
$zip = Join-Path $Root 'portable.zip'
if ((Get-FileHash -LiteralPath $zip).Hash -ne $SHA256) {throw 'Fixture digest mismatch.'}
Expand-Archive -LiteralPath $zip -DestinationPath $Root
$test = Join-Path $Root 'recovery-test.exe'
$env:DROPO_TEST_SINGBOX = Join-Path $Root 'sing-box.exe'
$env:DROPO_RECOVERY_LAB = '1'
try {
    $flags = @('-test.run=^Test(Recovery|NetworkMemory)','-test.v','-test.timeout=2m')
    # Windows PowerShell remoting can promote diagnostic stderr from a
    # deliberately invalid TLS fixture to an ErrorRecord. The Go test process
    # owns the verdict for all subtests.
    $ErrorActionPreference = 'Continue'
    $lines = @(& $test @flags 2>&1 | ForEach-Object { $_.ToString() })
    $code = $LASTEXITCODE
    $ErrorActionPreference = 'Stop'
    [PSCustomObject]@{success=($code -eq 0); passed=@($lines | Where-Object { $_ -match '^\s*--- PASS:' }); diagnostics=@($lines | Where-Object { $_ -match 'FAIL|timed out|could not|fatal' })}
} finally {
    Remove-Item Env:DROPO_TEST_SINGBOX,Env:DROPO_RECOVERY_LAB
}
