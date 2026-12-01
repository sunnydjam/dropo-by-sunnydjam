package main

import (
	"dropocore/aicatalog"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	traffic "dropo/trafficorchestrator"
)

func (a *App) buildNativeTrafficPlan(selections map[string]serviceWinwsSelection) (traffic.TrafficPlan, error) {
	strategies := traffic.BuiltinStrategies()
	strategySet := make(map[string]struct{}, len(strategies))
	for _, strategy := range strategies {
		strategySet[strategy.ID] = struct{}{}
	}
	plan := traffic.TrafficPlan{
		Revision:        1,
		CatalogRevision: traffic.BuiltinCatalogRevision,
		Strategies:      strategies,
		DirectRules: []traffic.DirectRule{{
			ID:             "latency-sensitive-direct",
			DomainSuffixes: append([]string(nil), DirectDomainSuffixes...),
			IPCIDRs:        append([]string(nil), DirectIPCIDRs...),
			ProcessNames:   append([]string(nil), DirectProcessNames...),
		}},
	}
	if a != nil && a.trafficEngine != nil {
		plan.Revision = a.trafficEngine.CurrentPlan().Revision + 1
	}
	if a != nil && a.storage != nil &&
		NormalizeRoutingMode(a.storage.GetAppSettings().RoutingMode) == RoutingModeAllTraffic {
		// WireGuard may activate WinDivert alongside the catalog TUN. Only
		// WireGuard actions belong in that plan; saved service choices are idle.
		plan.DirectRules = nil
		a.addNativeWireGuardRules(&plan)
		return plan, traffic.ValidatePlan(plan)
	}
	var settings GlobalAppSettings
	if a != nil && a.storage != nil {
		settings = a.storage.GetAppSettings()
	}
	for _, binding := range settings.ApplicationBindings {
		if binding.Service == personalAppVPN {
			plan.VPNAppPaths = append(plan.VPNAppPaths, binding.Path)
		}
	}
	for _, service := range servicesWithApplicationBindings(settings) {
		selection, selected := selections[service.Tag]
		if !selected || aicatalog.VPNOnly(service.Tag) {
			continue
		}
		candidateIDs := nativeStrategyIDsForService(service.Tag)
		if len(candidateIDs) == 0 {
			return traffic.TrafficPlan{}, fmt.Errorf("service %s has no native strategy candidates", service.Tag)
		}
		rule := nativeServiceRule(service, candidateIDs)
		if service.Tag == "discord" && a != nil && a.discordRealtime != nil {
			_, tcpPorts, udpPorts, udpIPs := a.discordRealtime.snapshot()
			rule.TCPPorts = append(rule.TCPPorts, tcpPorts...)
			rule.TCPPorts = uniqueSortedPorts(rule.TCPPorts)
			// A nil UDP port list deliberately means all ports. Discord allocates
			// voice/video ports dynamically; IP/fingerprint proof provides scope.
			rule.UDPPorts = nil
			for _, ip := range udpIPs {
				if parsed := net.ParseIP(ip); parsed != nil {
					if parsed.To4() != nil {
						rule.IPCIDRs = append(rule.IPCIDRs, ip+"/32")
					} else {
						rule.IPCIDRs = append(rule.IPCIDRs, ip+"/128")
					}
				}
			}
			for index, port := range udpPorts {
				if index >= len(udpIPs) {
					break
				}
				rule.ProbeTargets = append(rule.ProbeTargets, traffic.ProbeTarget{
					ID: fmt.Sprintf("discord-media-%d", index+1), Network: traffic.NetworkUDP,
					Kind: traffic.ProbeDiscordMedia, Host: udpIPs[index], Port: port, TimeoutMS: 2000,
				})
			}
		}
		strategyID := selection.Method.NativeStrategyID
		if _, ok := strategySet[strategyID]; !ok {
			return traffic.TrafficPlan{}, fmt.Errorf("service %s selected unknown native strategy %q", service.Tag, strategyID)
		}
		if !containsStringValue(candidateIDs, strategyID) {
			return traffic.TrafficPlan{}, fmt.Errorf("service %s selected non-candidate native strategy %q", service.Tag, strategyID)
		}
		// Keep the selected recipe first and preserve circular catalog order after
		// it. Discord realtime uses this same bounded order, so a persisted session
		// cursor cannot accidentally fall back to the first four catalog entries.
		candidateIDs = rotateStringValues(candidateIDs, strategyID)
		rule.CandidateStrategyIDs = append([]string(nil), candidateIDs...)
		plan.Services = append(plan.Services, rule)
		plan.Selections = append(plan.Selections, traffic.ServiceSelection{ServiceID: service.Tag, StrategyID: strategyID})
		plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: service.Tag, Kind: traffic.ServiceRouteZapret})
	}
	if selection, selected := selections[commonBlockedServiceTag]; selected {
		catalog, err := a.loadBlockedCatalogCached()
		if err != nil {
			return traffic.TrafficPlan{}, fmt.Errorf("load common blocked catalog: %w", err)
		}
		strategyID := selection.Method.NativeStrategyID
		if _, ok := strategySet[strategyID]; !ok {
			return traffic.TrafficPlan{}, fmt.Errorf("unknown common blocked strategy %q", strategyID)
		}
		commonMethods := commonBlockedMethods()
		commonCandidateIDs := make([]string, 0, len(commonMethods))
		for _, method := range commonMethods {
			commonCandidateIDs = append(commonCandidateIDs, method.NativeStrategyID)
		}
		personalDomains, _ := settings.PersonalAddresses.Split()
		plan.Services = append(plan.Services, traffic.ServiceRule{
			ID: commonBlockedServiceTag, DisplayName: "Bundled blocked catalog",
			DomainSuffixes: append(catalog.Domains, personalDomains...), IPCIDRs: catalog.IPCIDRs,
			IPMatchPolicy: traffic.IPMatchHostless,
			TCPPorts:      []int{80, 443}, UDPPorts: []int{443},
			CandidateStrategyIDs: commonCandidateIDs,
			AllowVPNFallback:     true, AllowDirectFallback: false,
		})
		plan.Selections = append(plan.Selections, traffic.ServiceSelection{
			ServiceID: commonBlockedServiceTag, StrategyID: strategyID,
		})
		plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: commonBlockedServiceTag, Kind: traffic.ServiceRouteZapret})
	}
	if _, selecting := selections[commonBlockedServiceTag]; !selecting && a != nil && a.storage != nil && shouldUseSelectiveWindowsSession(a.storage.GetAppSettings()) {
		// The two catalog formats ship together in the verified runtime. Unit
		// fixtures without bundled filters may contain only named services.
		base := a.runtimeBasePath()
		if base != "" && fileExists(filepath.Join(base, "bin", FiltersFolder, blockedDomainsFileName)) {
			catalog, err := a.loadBlockedCatalogCached()
			if err != nil {
				return traffic.TrafficPlan{}, err
			}
			hasVPN, _ := configHasVPNProbeCandidates(a.storage.ActiveConfigFilePath())
			kind := traffic.ServiceRouteUnavailable
			if hasVPN {
				kind = traffic.ServiceRouteVPN
			}
			// The narrow sing-box TUN handles IP-only entries. Domain rules here
			// drive synthetic DNS and PAC without expanding WinDivert to all HTTPS.
			personalDomains, _ := settings.PersonalAddresses.Split()
			plan.Services = append(plan.Services, traffic.ServiceRule{ID: commonBlockedServiceTag, DisplayName: "Blocked domains", DomainSuffixes: append(catalog.Domains, personalDomains...)})
			plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: commonBlockedServiceTag, Kind: kind})
		}
	}
	a.addNativeVPNServiceRoutes(&plan)
	a.addNativeWireGuardRules(&plan)
	if err := traffic.ValidatePlan(plan); err != nil {
		return traffic.TrafficPlan{}, err
	}
	return plan, nil
}

func (a *App) addNativeVPNServiceRoutes(plan *traffic.TrafficPlan) {
	if a == nil || a.storage == nil || plan == nil {
		return
	}
	settings := a.storage.GetAppSettings()
	appendCustomVPNPlanRule(plan, settings.CustomVPNServices, settings.ApplicationBindings...)
	cache := a.loadServiceStrategyCache()
	hasVPN, _ := configHasVPNProbeCandidates(a.storage.ActiveConfigFilePath())
	known := make(map[string]bool, len(plan.Services))
	for _, rule := range plan.Services {
		known[rule.ID] = true
	}
	for _, service := range servicesWithApplicationBindings(settings) {
		method := FreeAccessServiceMethod(settings, service.Tag)
		if method == FreeAccessMethodDirect && len(service.ProcessNames) > 0 {
			plan.DirectRules = append(plan.DirectRules, traffic.DirectRule{ID: "app-" + service.Tag, ProcessNames: service.ProcessNames})
		}
		vpnRoute := method == FreeAccessMethodVPN
		if method == FreeAccessMethodAuto {
			if entry, ok := cache[service.Tag]; ok && entry.MethodTag == FreeAccessMethodVPN {
				vpnRoute = true
			} else if hasVPN && (service.RequiresVPN || !serviceHasFreeBypass(service.Tag) || !FreeMethodsAllowed(settings)) {
				vpnRoute = true
			}
		}
		unavailable := method != FreeAccessMethodDirect && (cache[service.Tag].MethodTag == NoRouteOutboundTag || !hasVPN && method == FreeAccessMethodAuto && (!serviceHasFreeBypass(service.Tag) || !FreeMethodsAllowed(settings)))
		if known[service.Tag] || (!vpnRoute && !unavailable) {
			continue
		}
		plan.Services = append(plan.Services, nativeServiceRule(service, nil))
		kind := traffic.ServiceRouteVPN
		if unavailable && method != FreeAccessMethodVPN && !(hasVPN && method == FreeAccessMethodAuto) {
			kind = traffic.ServiceRouteUnavailable
		}
		plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: service.Tag, Kind: kind})
		known[service.Tag] = true
	}
}

func rotateStringValues(values []string, first string) []string {
	index := -1
	for i, value := range values {
		if value == first {
			index = i
			break
		}
	}
	if index <= 0 {
		return append([]string(nil), values...)
	}
	result := make([]string, 0, len(values))
	result = append(result, values[index:]...)
	result = append(result, values[:index]...)
	return result
}

func nativeServiceRule(service FreeAccessService, strategyIDs []string) traffic.ServiceRule {
	rule := traffic.ServiceRule{
		ID: service.Tag, DisplayName: service.DisplayName, VPNOnly: aicatalog.VPNOnly(service.Tag),
		ExactHosts:           append([]string(nil), service.ExactHosts...),
		DomainSuffixes:       append([]string(nil), service.DomainSuffixes...),
		IPCIDRs:              append([]string(nil), service.IPCIDRs...),
		ProcessNames:         append([]string(nil), service.ProcessNames...),
		TCPPorts:             []int{80, 443},
		UDPPorts:             []int{443},
		CandidateStrategyIDs: append([]string(nil), strategyIDs...),
		AllowVPNFallback:     true,
		AllowDirectFallback:  false,
	}
	if len(rule.ProcessNames) > 0 {
		rule.ProcessMatchPolicy = traffic.ProcessMatchIdentity
	}
	if len(rule.IPCIDRs) > 0 {
		rule.IPMatchPolicy = traffic.IPMatchRequireContext
	}
	if service.Tag == "openai" {
		rule.ProcessDiscoveryUDPPortRanges = []traffic.PortRange{{First: 3478, Last: 3478}}
	}
	if service.Tag == "telegram" {
		// MTProto DCs may assign any TCP port. Native capture remains scoped
		// to the DC prefixes and routing still requires service identity.
		rule.TCPPorts = nil
	}
	if service.Tag == "discord" {
		rule.TCPPorts = append(rule.TCPPorts, normalizedDiscordTCPPorts(nil)...)
		rule.ProcessDiscoveryTCPPorts = discordProcessDiscoveryTCPPorts()
		rule.ProcessDiscoveryUDPPortRanges = discordProcessDiscoveryUDPPortRanges()
		rule.Fingerprints = []string{"stun", "discord-media"}
	}
	for index, targetURL := range service.ProbeTargets() {
		parsed, err := url.Parse(targetURL)
		if err != nil || parsed.Hostname() == "" {
			continue
		}
		port := 443
		if parsed.Scheme == "http" {
			port = 80
		}
		rule.ProbeTargets = append(rule.ProbeTargets, traffic.ProbeTarget{
			ID: fmt.Sprintf("%s-web-%d", service.Tag, index+1), Network: traffic.NetworkTCP,
			Kind: traffic.ProbeHTTP, URL: targetURL, Port: port, TimeoutMS: 5000,
		})
	}
	return rule
}

func discordProcessDiscoveryTCPPorts() []int {
	return []int{2053, 2083, 2087, 2096, 8443}
}

func discordProcessDiscoveryUDPPortRanges() []traffic.PortRange {
	return []traffic.PortRange{
		{First: 19294, Last: 19344},
		{First: 50000, Last: 50100},
	}
}

// nativeSelectiveCaptureCatalog is a stable session superset used only to
// construct the immutable WinDivert filter. The active TrafficPlan remains the
// authority for Direct/VPN/Zapret decisions; catalog membership alone never
// redirects a packet.
func nativeSelectiveCaptureCatalog() []traffic.ServiceRule {
	result := make([]traffic.ServiceRule, 0, len(DefaultFreeAccessServices))
	for _, service := range DefaultFreeAccessServices {
		rule := nativeServiceRule(service, nil)
		if service.Tag == "discord" {
			// Discord voice/media ports are allocated dynamically. The CIDR still
			// requires Discord.exe identity before the active plan redirects it.
			rule.UDPPorts = nil
		}
		result = append(result, rule)
	}
	return result
}

func servicesWithApplicationBindings(settings GlobalAppSettings) []FreeAccessService {
	if len(settings.ApplicationBindings) == 0 {
		return DefaultFreeAccessServices
	}
	services := slices.Clone(DefaultFreeAccessServices)
	for i := range services {
		services[i].ProcessNames = slices.Clone(services[i].ProcessNames)
		for _, binding := range settings.ApplicationBindings {
			if binding.Service == services[i].Tag {
				services[i].ProcessNames = append(services[i].ProcessNames, binding.Path)
			}
		}
	}
	return services
}

// nativeSelectiveCaptureCatalogForSettings keeps the immutable session filter
// limited to services that have an explicit non-direct policy. Browser traffic
// for selected VPN domains is still handled through fake DNS, while curated
// process/CIDR evidence captures native apps. Direct services never contribute
// Discord discovery ranges or provider CIDRs to the WinDivert filter.
func nativeSelectiveCaptureCatalogForSettings(settings GlobalAppSettings) []traffic.ServiceRule {
	result := make([]traffic.ServiceRule, 0, len(DefaultFreeAccessServices))
	for _, service := range servicesWithApplicationBindings(settings) {
		method := FreeAccessServiceMethod(settings, service.Tag)
		if method == FreeAccessMethodDirect {
			continue
		}
		if method == FreeAccessMethodAuto && !FreeAccessServiceEnabled(settings, service.Tag) {
			continue
		}
		rule := nativeServiceRule(service, nil)
		if service.Tag == "discord" {
			// Discord media endpoints are dynamic, but this discovery scope is
			// present only when Discord itself has a non-direct route.
			rule.UDPPorts = nil
		}
		result = append(result, rule)
	}
	return result
}

func (a *App) addNativeWireGuardRules(plan *traffic.TrafficPlan) {
	if a == nil || a.storage == nil || plan == nil {
		return
	}
	settings, err := a.storage.GetUserSettings()
	if err != nil {
		return
	}
	for index, config := range settings.WireGuardConfigs {
		workID := fmt.Sprintf("work-%d", index+1)
		work := traffic.WorkNetworkRule{ID: workID}
		for _, cidr := range config.AllowedIPs {
			if _, _, err := net.ParseCIDR(strings.TrimSpace(cidr)); err == nil {
				work.IPCIDRs = append(work.IPCIDRs, strings.TrimSpace(cidr))
			}
		}
		for _, domain := range config.GetInternalDomains() {
			domain = strings.TrimPrefix(strings.TrimSpace(domain), ".")
			if domain != "" {
				work.DomainSuffixes = append(work.DomainSuffixes, domain)
			}
		}
		if len(work.IPCIDRs)+len(work.DomainSuffixes) > 0 {
			plan.WorkNetworks = append(plan.WorkNetworks, work)
		}
	}
	for _, endpoint := range a.wireGuardCamouflageTargetsForSession() {
		cidrs := make([]string, 0, len(endpoint.IPs))
		for _, ip := range endpoint.IPs {
			parsed := net.ParseIP(ip)
			if parsed == nil {
				continue
			}
			if parsed.To4() != nil {
				cidrs = append(cidrs, ip+"/32")
			} else {
				cidrs = append(cidrs, ip+"/128")
			}
		}
		if endpoint.Port < 1 || len(cidrs) == 0 {
			continue
		}
		id := fmt.Sprintf("wg-handshake-%d", endpoint.ConfigID+1)
		plan.Services = append(plan.Services, traffic.ServiceRule{
			ID: id, DisplayName: "WireGuard handshake " + endpoint.Tag,
			IPCIDRs: cidrs, UDPPorts: []int{endpoint.Port},
			IPMatchPolicy:        traffic.IPMatchRequireContext,
			Fingerprints:         []string{"wireguard-initiation", "wireguard-cookie"},
			CandidateStrategyIDs: []string{"native-decoy-split"},
			AllowDirectFallback:  false,
		})
		plan.Selections = append(plan.Selections, traffic.ServiceSelection{ServiceID: id, StrategyID: "native-decoy-split"})
		plan.Routes = append(plan.Routes, traffic.ServiceRoute{ServiceID: id, Kind: traffic.ServiceRouteZapret})
	}
}

func uniqueSortedPorts(values []int) []int {
	set := make(map[int]struct{}, len(values))
	for _, value := range values {
		if value > 0 && value <= 65535 {
			set[value] = struct{}{}
		}
	}
	result := make([]int, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Ints(result)
	return result
}
