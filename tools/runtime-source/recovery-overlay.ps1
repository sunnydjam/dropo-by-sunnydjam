# Instrument the three network outcomes in the checksum-pinned Windows router.
# The module cache is read-only. An upstream change must match each anchor once.
function New-RecoveryOverlay([string]$Source, [string]$Work) {
    $original = Join-Path $Source 'route/conn.go'
    $content = [IO.File]::ReadAllText($original).Replace("`r`n", "`n")
    $edits = [ordered]@{
        'var remoteString string' = "dropoDialFailure(&metadata, err)`n`t`tvar remoteString string"
        'ctx = adapter.WithContext(ctx, &metadata)' = "dropoRouted(&metadata)`n`tctx = adapter.WithContext(ctx, &metadata)"
        '_, err := bufio.CopyWithIncreateBuffer(destination, source, bufio.DefaultIncreaseBufferAfter, bufio.DefaultBatchSize)' = "count, err := bufio.CopyWithIncreateBuffer(destination, source, bufio.DefaultIncreaseBufferAfter, bufio.DefaultBatchSize)`n`tif direction { dropoReadOutcome(adapter.ContextFrom(ctx), count, err) }"
    }
    # UDP has its own similar error branch and must never enter discovery.
    $boundary = $content.IndexOf('func (m *ConnectionManager) NewPacketConnection(')
    if ($boundary -lt 0) { throw 'Missing TCP/UDP boundary' }
    $tcp = $content.Substring(0, $boundary)
    $tail = $content.Substring($boundary)
    foreach ($key in $edits.Keys) {
        $part = if ($key.StartsWith('_,')) { $tail } else { $tcp }
        if ([regex]::Matches($part,[regex]::Escape($key)).Count -ne 1) { throw "Unexpected recovery overlay anchor: $key" }
        if ($key.StartsWith('_,')) { $tail = $part.Replace($key,$edits[$key]) } else { $tcp = $part.Replace($key,$edits[$key]) }
    }
    $utf8 = [Text.UTF8Encoding]::new($false)
    $staged = Join-Path $Work 'upstream'
    Copy-Item -LiteralPath $Source -Destination $staged -Recurse
    . (Join-Path $PSScriptRoot 'dns-overlay.ps1')
    Add-DropoDNSMemory $staged
    $patched = Join-Path $staged 'route/conn.go'
    (Get-Item -LiteralPath $patched).IsReadOnly = $false
    [IO.File]::WriteAllText($patched,$tcp+$tail,$utf8)
    $routerFile = Join-Path $staged 'route/route.go'
    $router = [IO.File]::ReadAllText($routerFile)
    $anchor = 'chain, err := resolveOutbound(selectedOutbound, N.NetworkTCP)'
    if ([regex]::Matches($router,[regex]::Escape($anchor)).Count -ne 1) { throw 'Unexpected outbound selection anchor' }
    $guard = @'
if tag := selectedOutbound.Tag(); tag == "dropo-recovered" || tag == "dropo-guard-recovered" {
        // A DNS reverse-map can name a different tenant on the same CDN IP.
        // Only accept the exact hostname the rule matched from CONNECT or TLS.
        if !dropoTrustedMatch(&metadata) {
            selectedOutbound, _ = r.outbound.Outbound("direct")
            if selectedOutbound == nil { buf.ReleaseMulti(buffers); return E.New("missing ordinary outbound") }
        }
    }
'@
    (Get-Item -LiteralPath $routerFile).IsReadOnly = $false
    [IO.File]::WriteAllText($routerFile,$router.Replace($anchor,$guard.Replace("`r`n","`n")+"`n`t"+$anchor),$utf8)
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'recovery.go.txt') -Destination (Join-Path $staged 'route/dropo_recovery.go')
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'recovery_test.go.txt') -Destination (Join-Path $staged 'route/dropo_recovery_test.go')
    $domainFile = Join-Path $staged 'route/rule/rule_item_domain.go'
    $domain = [IO.File]::ReadAllText($domainFile).Replace("`r`n","`n")
    $memoEdits = [ordered]@{
        "`tdescription string`n}" = "`tdescription string`n`tcache *dropoDomainCache`n}"
        "description,`n`t}, nil" = "description, nil,`n`t}, nil"
        '"domain/domain_suffix=<binary>",' = '"domain/domain_suffix=<binary>", newDropoDomainCache(),'
        'return r.matcher.Match(strings.ToLower(domainHost))' = "host := strings.ToLower(domainHost)`n`tif r.cache != nil { return r.cache.match(host,r.matcher) }`n`treturn r.matcher.Match(host)"
    }
    foreach ($key in $memoEdits.Keys) {
        if ([regex]::Matches($domain,[regex]::Escape($key)).Count -ne 1) { throw "Unexpected domain matcher anchor: $key" }
        $domain = $domain.Replace($key,$memoEdits[$key])
    }
    (Get-Item -LiteralPath $domainFile).IsReadOnly = $false
    [IO.File]::WriteAllText($domainFile,$domain,$utf8)
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'domain-cache.go.txt') -Destination (Join-Path $staged 'route/rule/dropo_domain_cache.go')
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'domain-cache_test.go.txt') -Destination (Join-Path $staged 'route/rule/dropo_domain_cache_test.go')
    foreach ($file in @('go.mod','go.sum')) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $file) -Destination $Work }
    [IO.File]::AppendAllText((Join-Path $Work 'go.mod'), "`nreplace github.com/sagernet/sing-box => ./upstream`n",$utf8)
}
