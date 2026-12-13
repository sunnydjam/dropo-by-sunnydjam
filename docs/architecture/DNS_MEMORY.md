# DNS memory in 4.0.48

The same checksum-locked addition to sing-box 1.14.9 runs in the Windows runtime and the Android bridge. The build stages a private copy of the module. See tools/runtime-source/dns-overlay.ps1 and app/mobile/dropocore/dnsmemory. Tests use the staged module. No port or system-wide resolver is installed.

## Routing and scope

Existing classification, local and corporate rules, explicit Direct, system DNS, bootstrap and FakeIP keep their priority. Only standard IN A/AAAA queries assigned to a verified managed encrypted transport with detour proxy and an active Dropo selector enter the pool. A query rejected by the engine's address-family policy stays rejected. The DNS strategy of the client-facing TUN remains ipv4_only. IPv6 transport to the VPN entrance is separate. Private browser DoH and traffic addressed by IP can bypass this cache.

The application supplies the Windows runtime with the opaque source-tag to region mapping. Android managed candidates carry the catalog family in their tag. An unknown selector, a custom resolver or a modified detour retains its normal engine path. The runtime scopes positive answers to its own instance, network reset generation, selected route, name and type. Source changes, network resets and catalog replacements retire pending work. Changing the traffic policy re-evaluates routing before any cache hit.

Only names covered by the signed catalog use adaptive scheduling. Other names retain the configured DNS failover rules. Initial order for an unmeasured pool follows the selected region.

| Exit | First | Second | Third |
| --- | --- | --- | --- |
| Free / France | French DoT | Finnish DoH | Moscow DoH |
| Turbo / Finland | Finnish DoH | French DoT | Moscow DoH |

On subsequent requests, fewer recent failures take priority, followed by smoothed response time in 50 ms bands. Ties keep regional order. Health observations expire after 30 seconds. The next attempt starts immediately on failure or after twice the current leader's measured latency, bounded to 100–250 ms per step (250 ms on a cold start). Each operation has a 1500 ms pool budget, subject to caller deadlines. A successful answer cancels the other attempts without counting cancellation as failure. Three failures put a server on cooldown for 30 seconds. If all servers are cooling down, one attempt goes to the first due to recover.

After a Windows network reset, the stock managed configuration can check the encrypted pool with one A lookup for example.com after 750 ms, at most once per 15 seconds. The check is skipped if an actual lookup already started or the selected route changed. It does not replay user queries or populate the answer cache. Android and custom configurations do not issue this probe.

Repeated questions share one operation. Each runtime admits 128 simultaneous unique questions. The LRU holds 4096 entries. The hot-name refresh is demand driven, starts in the final 20% of TTL on repeated access, and is skipped when eight operations are already pending. There is no idle refresh of user names. Failed cold lookups trigger a short retry delay. Valid NXDOMAIN and empty answers retire previous data.

Positive IN records have a one-hour upper bound. After an outage, expired positive records can be used for up to 30 seconds for googlevideo.com, 60 seconds for Telegram Web, AI and other listed services, and 300 seconds for Discord, YouTube pages and the general Telegram group. Emergency replies have TTL zero. Older records and unknown names are ineligible. The exact DNS targets of users stay in RAM. Network memory shows per-service counts, hit and fallback counts, elapsed network time and the catalog revision. The aggregate snapshot is throttled to ten seconds and hidden after five minutes.

## Signed catalog

Each release includes catalog.json. The operator publishes signed revisions at /.well-known/dropo-dns-v1.json on app.droponevedimka.ru and dropo.fun. Only a dedicated Ed25519 key can authorize a bounded update. No executable, resolver endpoint or traffic policy is accepted. Verification checks purpose, revision, family, public addresses and expiry. The allowed domain set and maximum stale intervals are bounded by the embedded catalog. The last accepted file is replaced atomically. After expiry the embedded baseline is used. A catalog refresh is due at startup after six hours or after twelve hours of continuous operation, with jitter. A DNS pool failure can wake the control-plane fetcher at most once per fifteen minutes. No user query name appears in the request.

Run the following on the provisioned operator workstation using the protected operator store. Increase the revision for each publication. Omit --publish for validation. Use --install only for initial provisioning. The --snapshot option obtains short-lived answers for a fixed set of names from both regional resolvers. Snapshots are only available during their original lifetime, capped by the per-service emergency limit. Publish a new revision during an incident if needed. Never extend the lifetime by replay. Catalog signatures are valid for 60 days. Publish ahead of expiry.

```powershell
python tools/dns/publish.py --infra E:/vpn-servers --revision 3 --snapshot --publish
```

Verify both public URLs using go run ./dnsmemory/cmd/validate from app/mobile/dropocore with the response on stdin. For rollback publish known-good policy data under a newer revision. To suspend remote emergency responses publish without --snapshot. Windows project signing and Android Play signing remain independent from the DNS catalog key.
