# Staged, checksum-locked sing-box sources only. No edits in GOMODCACHE.
function Add-DropoDNSMemory([string]$Stage) {
    $src=Join-Path $PSScriptRoot '../../app/mobile/dropocore/dnsmemory'
    $pins=(Get-Content (Join-Path $PSScriptRoot 'runtime.lock.json') -Raw | ConvertFrom-Json).files
    $out=Join-Path $Stage 'dns/dnsmemory'
    New-Item -ItemType Directory -Path $out | Out-Null
    foreach ($name in 'policy.go','catalog.json','dns-memory.go.txt','dns-memory_test.go.txt','dns-overlay.ps1') {
        $file=if ($name -in 'policy.go','catalog.json') { Join-Path $src $name } else { Join-Path $PSScriptRoot $name }
        if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $pins.$name) { throw "DNS source lock mismatch: $name" }
        if ($name -eq 'dns-overlay.ps1') { continue }
        if ($name.EndsWith('.txt')) { $dest=Join-Path $Stage ('dns/'+$name.Replace('.txt','').Replace('-','_')) }
        else { $dest=Join-Path $out $name }
        Copy-Item -LiteralPath $file -Destination $dest
    }
    $hook=@'
if isSimpleRequest && !c.disableCache && responseChecker == nil && c.dropo != nil && c.dropo.eligible(transport.Tag(),message,options) {
        if _,loop:=adapter.DNSTransportTagFromContext(ctx); !loop {
            if !allowWait { return nil,nil,exchangeWait,nil }
            reply,err:=c.dropo.exchange(ctx,message)
            return nil,reply,exchangeDone,err
        }
    }
'@
    foreach($file in 'client','router') {
        $p=Join-Path $Stage "dns/$file.go"
        $text=[IO.File]::ReadAllText($p).Replace("`r`n","`n")
        $edits=if($file -eq 'client'){[ordered]@{
           'type Client struct {'="type Client struct {`n`tdropo *dropoMemory"
           'message = c.prepareExchangeMessage(message, options)'=($hook.Replace("`r`n","`n")+"`n`tmessage = c.prepareExchangeMessage(message, options)")
           'func (c *Client) ClearCache() {'="func (c *Client) ClearCache() {`n`tc.dropo.reset()"
        }}else{[ordered]@{
           'if options.ReverseMapping {'="router.client.(*Client).dropo=newDropoMemory(router,options)`n`tif options.ReverseMapping {"
           'func (r *Router) ResetNetwork() {'="func (r *Router) ResetNetwork() {`n`tif c,ok:=r.client.(*Client);ok{c.dropo.resetNetwork()}"
        }}
        foreach ($anchor in $edits.Keys) {
            if ([regex]::Matches($text,[regex]::Escape($anchor)).Count -ne 1) {throw "Unexpected DNS anchor: $anchor"}
            $text=$text.Replace($anchor,$edits[$anchor])
        }
        (Get-Item -LiteralPath $p).IsReadOnly=$false
        [IO.File]::WriteAllText($p,$text,[Text.UTF8Encoding]::new($false))
    }
}
