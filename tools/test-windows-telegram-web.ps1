param([Parameter(Mandatory)][string]$Root, [Parameter(Mandatory)][string]$FreeURI, [switch]$SimulateDirectBlock, [switch]$DiagnosticOnly)

# Inside the dedicated guest, with the published portable.zip and the compiled
# Windows Go test executable in the same task-owned directory.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$marker = Get-Content -Raw -LiteralPath 'C:\ProgramData\DropoLab\isolation.json' | ConvertFrom-Json
$Root = (Resolve-Path -LiteralPath $Root).ProviderPath
if ($env:COMPUTERNAME -ne 'DROPO-LAB' -or !$marker.guestOnly -or $marker.platform -ne 'hyper-v' -or
    (Split-Path -Parent $Root) -cne 'C:\DropoLab' -or (Split-Path -Leaf $Root) -notmatch '^telegram-web-[a-f0-9]{32}$' -or
    (Get-Process -Name dropo-core -ErrorAction SilentlyContinue)) { throw 'An idle, isolated Dropo guest is required.' }
$env:DROPO_DATA_DIR = Join-Path $Root 'data'
$env:TMP = $Root
$env:TEMP = $Root
$bridge = 'http://127.0.0.1:32890'
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$oldRun = (Get-ItemProperty $runKey -ErrorAction SilentlyContinue).dropo
$result = [ordered]@{ phase='extract'; paths=@(); passed=$false; coreStopped=$false }
function Bridge($path,$body=$null) {
    $headers = @{'X-Dropo-Token'=$token}
    if ($null -eq $body) { return Invoke-RestMethod -Uri "$bridge$path" -Headers $headers -TimeoutSec 5 }
    Invoke-RestMethod -Uri "$bridge$path" -Headers $headers -Method Post -ContentType 'application/json' -Body (ConvertTo-Json -InputObject $body -Depth 6 -Compress) -TimeoutSec 75
}
function Call($method,$params=@()) {
    $reply = Bridge '/api/call' @{method=$method;args=@($params)}
    if ($reply.success -eq $false) { throw "Bridge rejected $method" }
    return $reply
}
try {
    $physical=(Find-NetRoute -RemoteIPAddress '149.154.167.99' | Where-Object DestinationPrefix | Select-Object -First 1).InterfaceAlias
    if (!$physical -or $physical -match 'Dropo') {throw 'Expected an idle physical interface'}
    $pkg = Join-Path $Root 'app'
    Expand-Archive -LiteralPath "$Root\portable.zip" -DestinationPath $pkg
    $exe = Get-ChildItem -LiteralPath $pkg -Recurse -Filter dropo-core.exe -File | Select-Object -First 1
    $core = Start-Process -FilePath $exe.FullName -ArgumentList '--listen','127.0.0.1:32890','--no-tray' -WindowStyle Hidden -PassThru
    $tokenPath = Join-Path $env:DROPO_DATA_DIR 'bridge-token'
    $deadline = (Get-Date).AddSeconds(35)
    while (!(Test-Path $tokenPath) -and (Get-Date) -lt $deadline -and !$core.HasExited) { Start-Sleep -Milliseconds 250 }
    $token = (Get-Content -Raw -LiteralPath $tokenPath).Trim()
    $result.phase='configure'
    $null = Call 'AddManagedVPNSource' @('dropo-individual-free','Dropo Free',$FreeURI,$true)
    $FreeURI = $null
    $primary = (Call 'GetVPNSources').sources | Where-Object public_catalog_id -eq 'dropo-individual-free' | Select-Object -First 1
    if (!$primary.id) { throw 'No owned Free source' }
    $null = Call 'SetManagedIngress' @($primary.id,'hysteria2')
    $null = Call 'SetRoutingMode' @('all_traffic')
    $result.phase='connect'
    $reply=Bridge '/api/connect' @{}
    if (!$reply.success) { throw 'Core connect failed' }
    $state=Bridge '/api/status'
    $result.version=$state.version.version
    $result.mode=$state.routingMode
    $result.networkMode=$state.networkMode
    $result.bestInterface=@(Find-NetRoute -RemoteIPAddress '149.154.167.99' | Where-Object DestinationPrefix | Select-Object -ExpandProperty InterfaceAlias)
    $result.tun=[bool]$state.connected
    $cfg=Get-Content -LiteralPath $state.configPath -Raw | ConvertFrom-Json
    $msk=@($cfg.outbounds | Where-Object { $_.type -eq 'hysteria2' -and $_.server -eq 'cdn.droponevedimka.ru' -and $_.server_port -eq 2453 })
    if ($msk.Count -ne 1) { throw 'Missing unique Free Moscow Hysteria2' }
    $mskTag=$msk[0].tag
    $clash=$cfg.experimental.clash_api
    if ($clash.external_controller -notmatch '^127\.0\.0\.1:\d+$' -or !$clash.secret) {throw 'Missing local selector'}
    $api='http://'+$clash.external_controller
    $auth=@{Authorization='Bearer '+$clash.secret}
    $result.phase='verify-selector'
    $deadline=(Get-Date).AddSeconds(12)
    do {
        $result.pinned=(Invoke-RestMethod -Uri "$api/proxies/auto-select" -Headers $auth -TimeoutSec 4).now -ceq $mskTag
        if (!$result.pinned) {Start-Sleep -Milliseconds 250}
    } while (!$result.pinned -and (Get-Date) -lt $deadline)
    if (!$result.pinned) {throw 'Unexpected active source'}
    $result.phase='browser'
    $result.systemPAC=[bool](Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings' -ErrorAction SilentlyContinue).AutoConfigURL
    $result.matchingRoutes=@(Get-NetRoute -AddressFamily IPv4 | Where-Object {
        $ip,$bits=$_.DestinationPrefix.Split('/')
        $address=[IPAddress]::Parse($ip).GetAddressBytes()
        $target=[IPAddress]::Parse('149.154.167.99').GetAddressBytes()
        $match=$true
        for ($i=0; $i -lt [int]$bits; $i++) {
            $mask=128 -shr ($i%8)
            if (($address[[int][math]::Floor($i/8)] -band $mask) -ne ($target[[int][math]::Floor($i/8)] -band $mask)) {$match=$false;break}
        }
        $match
    } | Select-Object DestinationPrefix,InterfaceAlias,RouteMetric)
    if ($SimulateDirectBlock) {
        $addresses=@('web.telegram.org','kws2.web.telegram.org','kws4-1.web.telegram.org' | ForEach-Object {
            Resolve-DnsName -Name $_ -Type A -DnsOnly -ErrorAction Stop | Where-Object Type -eq A | Select-Object -ExpandProperty IPAddress
        } | Sort-Object -Unique)
        if (!$addresses -or @($addresses | Where-Object {$_ -notmatch '^149\.154\.(?:16[0-9]|17[0-5])\.'}).Count) {throw 'Unexpected Telegram test destination'}
        $firewallRule='Dropo-Lab-Telegram-'+[guid]::NewGuid().ToString('N')
        $null=New-NetFirewallRule -Name $firewallRule -DisplayName $firewallRule -InterfaceAlias $physical -RemoteAddress $addresses -Direction Outbound -Action Block -Profile Any
        $result.blockedPhysical=@($addresses)
        $physicalIP=(Get-NetIPAddress -InterfaceAlias $physical -AddressFamily IPv4 | Where-Object AddressState -eq Preferred | Select-Object -First 1).IPAddress
        $null=& curl.exe --noproxy '*' --interface $physicalIP --resolve ('web.telegram.org:443:'+$addresses[0]) --connect-timeout 3 --max-time 5 --silent --output NUL https://web.telegram.org/k/
        $result.blockControlExit=$LASTEXITCODE
        if ($result.blockControlExit -eq 0) {throw 'Physical block did not take effect'}
    }
    $env:DROPO_TELEGRAM_TUN='1'
    $env:DROPO_TELEGRAM_MIXED_PORT=($cfg.inbounds | Where-Object type -eq mixed | Select-Object -First 1).listen_port
    $env:DROPO_TELEGRAM_CONFIG=$state.configPath
    $tunName=($cfg.inbounds | Where-Object type -eq tun | Select-Object -First 1).interface_name
    $env:DROPO_TELEGRAM_ROUTE_MATCH=if ($result.bestInterface -contains $tunName) {'1'} else {'0'}
    $testName=if ($DiagnosticOnly) {'TestTelegramWebGuestRouteDiagnostic'} else {'TestTelegramWebGuestTUN'}
    $test=Start-Process -FilePath "$Root\telegram-test.exe" -ArgumentList ("-test.run=^"+$testName+'$'),'-test.v','-test.timeout=280s' -RedirectStandardOutput "$Root\trace.txt" -RedirectStandardError "$Root\stderr.txt" -PassThru -WindowStyle Hidden
    $null=$test.Handle
    $seen=@{}
    $deadline=(Get-Date).AddSeconds(290)
    while (!$test.HasExited -and (Get-Date) -lt $deadline) {
        $connections=(Invoke-RestMethod -Uri "$api/connections" -Headers $auth -TimeoutSec 4).connections
        foreach ($flow in $connections) {
            $name=[string]$flow.metadata.host
            $address=[string]$flow.metadata.destinationIP
            if ($name -notmatch '^(?:[a-z0-9-]+\.)*web\.telegram\.org$') {
                if ($name -or $address -notmatch '^149\.154\.(?:16[0-9]|17[0-5])\.' -or $flow.metadata.processPath -notmatch 'msedge\.exe') {continue}
                $name=''
            }
            $pinned=$flow.chains -contains $mskTag
            $inbound=[string]$flow.metadata.type
            $seen["$name/$address/$pinned/$inbound"]=@{host=$name;ip=$address;moscow=$pinned;inbound=$inbound;chains=@($flow.chains)}
        }
        Start-Sleep -Milliseconds 150
    }
    if (!$test.HasExited) {throw 'Browser test deadline'}
    $test.WaitForExit()
    $result.exit=$test.ExitCode
    $result.lines=[IO.File]::ReadAllLines("$Root\trace.txt")
    $result.paths=@($seen.Values)
    $lines=@((Bridge '/api/logs?lastN=2000').logs)
    $result.telegramTrace=@($lines | Where-Object {
        $_ -match '(?:dns: .*?(?:web\.telegram\.org)|(?:inbound/(?:tun|mixed)|outbound/(?:hysteria2|direct)).*(?:web\.telegram\.org|149\.154\.167\.99):443)' } | Select-Object -Last 24)
    $result.pinnedAfter=(Invoke-RestMethod -Uri "$api/proxies/auto-select" -Headers $auth -TimeoutSec 4).now -ceq $mskTag
    $result.passed=$result.exit -eq 0 -and $result.pinnedAfter -and ($DiagnosticOnly -or @($seen.Values | Where-Object {$_.moscow -and $_.inbound -match '^tun(?:/|$)'}).Count -gt 0)
    $result.phase='completed'
} catch {
    $result.failure=$_.Exception.GetType().Name
    if ($_.Exception.Response) {$result.httpStatus=[int]$_.Exception.Response.StatusCode}
    if ($_.Exception.Message -match '^(Core connect failed|Missing unique Free Moscow Hysteria2|No owned Free source|Unexpected active source|Browser test deadline|Bridge rejected \w+|Missing local selector)$') { $result.detail=$_.Exception.Message }
    $result.line=$_.InvocationInfo.ScriptLineNumber
} finally {
    $env:DROPO_TELEGRAM_TUN=$null
    $env:DROPO_TELEGRAM_MIXED_PORT=$null
    $env:DROPO_TELEGRAM_CONFIG=$null
    $env:DROPO_TELEGRAM_ROUTE_MATCH=$null
    if ($firewallRule) {
        Remove-NetFirewallRule -Name $firewallRule -ErrorAction SilentlyContinue
        $result.firewallRestored=!(Get-NetFirewallRule -Name $firewallRule -ErrorAction SilentlyContinue)
    }
    if ($test -and !$test.HasExited) {$test.Kill();$test.WaitForExit()}
    if ($core -and !$core.HasExited -and $token) {
        try {$null=Bridge '/api/disconnect' @{} } catch {}
        try {$null=Bridge '/api/quit' @{}; $null=Bridge '/api/quit/finalize' @{} } catch {}
    }
    if ($core -and !$core.HasExited -and !$core.WaitForExit(10000)) {$core.Kill();$core.WaitForExit()}
    $result.coreStopped=$core -and $core.HasExited
    if ($exe) {
        $shell=Join-Path (Split-Path -Parent $exe.DirectoryName) 'dropo.exe'
        $current=(Get-ItemProperty $runKey -ErrorAction SilentlyContinue).dropo
        if ($current -cin @("$shell --autostart",('"' + $shell + '" --autostart')) -and $current -cne $oldRun) {
            if ($null -eq $oldRun) {Remove-ItemProperty $runKey -Name dropo} else {Set-ItemProperty $runKey -Name dropo -Value $oldRun}
        }
    }
    $result.autostartRestored=(Get-ItemProperty $runKey -ErrorAction SilentlyContinue).dropo -ceq $oldRun
}
[pscustomobject]$result
