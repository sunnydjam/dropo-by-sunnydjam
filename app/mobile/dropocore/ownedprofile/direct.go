package ownedprofile

import (
	"crypto/sha256"
	"dropocore/dnspolicy"
	"dropocore/regionmap"
	"dropocore/residential"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// These identify Dropo's dedicated REALITY ingress, not a user credential.
const finlandPublicKey = "TB8FIOdQ6nJc4M4pKScvt6isIN97rwcBjwzzhWSSPjs"
const finlandShortID = "156fc43012055390"
const latviaRealityName = "api.droponevedimka.in"
const latviaPublicKey = "J26jwaXFR_4DrAswgMXV0Z-ME_c6HJc543f06CridSM"
const latviaShortID = "3613ced3f53e2f97"
const FinlandIngressHostname = "fi1.dropo.fun"
const moscowPublicKey = "hOW3VMYbr95p3qB8j508XbSQT3LCCj2zG83MW_3D-hE"
const SecondaryHostname = "cdn2.droponevedimka.ru"
const SecondaryIPv4 = "195.133.56.56"
const SecondaryIPv6 = "2a0d:8480:0:33a::1"

const moscowShortID = "0ad55d50aab7547f"

const (
	Hysteria    = "hysteria2"
	Reality     = "tcp"
	XHTTP       = "xhttp"
	ExtraSuffix = "-regional-extra"
)

func IsFinlandReserveID(id string) bool {
	return id == Free+"-fi-tcp" || id == Boost+"-fi-tcp"
}

type regionalEndpoint struct {
	ip, tlsName, realityName, realityKey, shortID string
	port                                          int
}

const IPv6Suffix = "-ipv6"

func regionalIPv6(id string) string {
	if id == Free {
		return regionmap.CurrentIPv6().France
	}
	return regionmap.CurrentIPv6().Finland
}

// RegionalIPv6ID recognizes only the three scoped IDs for each owned tier.
func RegionalIPv6ID(id string) bool {
	base, ok := strings.CutSuffix(id, IPv6Suffix)
	if !ok {
		return false
	}
	for _, tier := range []string{Free, Boost} {
		if base == tier+MainSuffix || base == tier+ExtraSuffix || (tier == Free && base == tier+"-lv-quic") || (tier == Boost && base == tier+"-fi-tcp") {
			return true
		}
	}
	return false
}
func DualStackReserves(id, raw string, now time.Time) []DirectReserve {
	v4 := DirectReserves(id, raw, now)
	routes := make([]DirectReserve, 0, 2*len(v4))
	v6 := regionalIPv6(id)
	for _, r := range v4 {
		u, _ := url.Parse(r.URI)
		u.Host = net.JoinHostPort(v6, u.Port())
		routes = append(routes, DirectReserve{ID: r.ID + IPv6Suffix, Name: r.Name, URI: u.String(), Ingress: r.Ingress})
	}
	return append(routes, v4...)
}

func regionalEndpointFor(provider string) regionalEndpoint {
	if provider == Free {
		return regionalEndpoint{regionmap.Current().France, dnspolicy.LatviaHostname, latviaRealityName, latviaPublicKey, latviaShortID, 2443}
	}
	return regionalEndpoint{regionmap.Current().Finland, FinlandIngressHostname, dnspolicy.FinlandHostname, finlandPublicKey, finlandShortID, 2444}
}

// IsManagedReality recognizes the exact regional socket and public identity.
func IsManagedReality(server string, port int, network, security, sni, key, shortID, fingerprint string) bool {
	if network != "tcp" || security != "reality" || fingerprint != "chrome" {
		return false
	}
	if (server == PrimaryHostname || server == PrimaryIPv4 || server == legacyPrimaryIPv4) && (port == 2453 || port == 2454) && sni == PrimaryHostname &&
		key == moscowPublicKey && shortID == moscowShortID {
		return true
	}
	for _, tier := range []string{Free, Boost} {
		e := regionalEndpointFor(tier)
		direct := (server == e.tlsName || server == e.ip || server == regionalIPv6(tier)) && port == e.port && sni == e.realityName
		second := IsSecondaryEndpoint(server) && port == e.port+10 && sni == SecondaryHostname
		if (direct || second) && key == e.realityKey && shortID == e.shortID {
			return true
		}
	}
	return false
}

type DirectReserve struct {
	ID, Name, URI, Ingress string
}

type Source struct {
	ID, Provider, URI string
	Disabled          bool
	ManagedIngress    string
}

func ValidIngress(id, ingress string) bool {
	if !IsPrimary(id) {
		return false
	}
	if ingress == "" {
		return true
	}
	method := strings.TrimPrefix(strings.TrimPrefix(ingress, "moscow2-"), "moscow-")
	return (method == Hysteria || method == Reality || method == XHTTP) &&
		(ingress == method || ingress == "moscow-"+method || ingress == "moscow2-"+method)
}

func PrefersRoute(provider, preference, candidate, method string) bool {
	return preference != "" && (preference == method || CandidateIngress(provider, candidate) == preference)
}

func NormalizeIngress(id, ingress string) string {
	if !IsPrimary(id) {
		return ""
	}
	switch {
	case ingress == "main":
		return XHTTP
	case ingress == "latvia" && id == Free:
		return Hysteria
	case ingress == "finland" && id == Boost:
		return Reality
	case ValidIngress(id, ingress):
		return ingress
	default:
		return ""
	}
}

// The first method only assigns the legacy tag ID. Session probes determine
// priority independently of the order used when building the config.
func RegionalIngress(id string) string {
	if id == Free {
		return Hysteria
	}
	if id == Boost {
		return Reality
	}
	return ""
}

func ExtraIngress(id string) string {
	if id == Free {
		return Reality
	}
	return Hysteria
}

func CandidateIngress(provider, candidate string) string {
	if RegionalIPv6ID(candidate) {
		candidate = strings.TrimSuffix(candidate, IPv6Suffix)
	}
	if IsPrimary(provider) && candidate == provider+ResidentialSuffix {
		return "residential-xhttp"
	}
	for _, method := range []string{Hysteria, Reality, XHTTP} {
		if candidate == SecondaryCandidateID(provider, method) {
			return "moscow2-" + method
		}
		if candidate == MoscowCandidateID(provider, method) {
			return "moscow-" + method
		}
	}
	switch candidate {
	case provider + "-lv-quic":
		if provider == Free {
			return Hysteria
		}
	case provider + "-fi-tcp":
		if provider == Boost {
			return Reality
		}
	case provider + MainSuffix:
		return XHTTP
	case provider + ExtraSuffix:
		return ExtraIngress(provider)
	}
	return ""
}

const ResidentialSuffix = "-residential"

func IsResidential(id string) bool {
	return id == Free+ResidentialSuffix || id == Boost+ResidentialSuffix
}

func ResidentialReserve(id, raw string, now time.Time) (DirectReserve, bool) {
	routes := DirectReserves(id, raw, now)
	for _, r := range routes {
		if r.Ingress != XHTTP {
			continue
		}
		primary, _ := url.Parse(raw)
		pool := "free"
		if id == Boost {
			pool = "boost"
		}
		entry, _ := url.Parse(r.URI)
		entry.Host = net.JoinHostPort(residential.Host(primary.User.Username(), pool), "443")
		entry.Fragment = "Резервный шлюз · " + RegionName(id)
		return DirectReserve{ID: id + ResidentialSuffix, Name: entry.Fragment, URI: entry.String(), Ingress: XHTTP}, true
	}
	return DirectReserve{}, false
}

func MoscowCandidateID(provider, method string) string {
	return provider + "-moscow-" + method
}

func SecondaryCandidateID(provider, method string) string {
	return provider + "-moscow2-" + method
}

func IsSecondaryEndpoint(server string) bool {
	return server == SecondaryHostname || server == SecondaryIPv4 || server == SecondaryIPv6
}

// The server generates an independent, random credential for each installation.
// Hash only that identity so renewals, status refreshes and retries keep the assignment.
func AssignedSecond(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return false
	}
	sum := sha256.Sum256([]byte("dropo-ingress-assignment-v1:" + strings.ToLower(u.User.Username())))
	return sum[0]&1 == 1
}

func OnAssignedIngress(candidate string, second bool) bool {
	return IsMoscowCandidate(candidate) && strings.Contains(candidate, "-moscow2-") == second
}

func IsMoscowCandidate(id string) bool {
	for _, provider := range []string{Free, Boost} {
		for _, method := range []string{Hysteria, Reality, XHTTP} {
			if id == MoscowCandidateID(provider, method) || id == SecondaryCandidateID(provider, method) {
				return true
			}
		}
	}
	return false
}

func MoscowReserves(id, raw string, now time.Time) []DirectReserve {
	if !IsPrimary(id) || Expired(id, raw, now) {
		return nil
	}
	primary, _ := url.Parse(raw)
	key := strings.ToLower(primary.User.Username())
	port := "2453"
	if id == Boost {
		port = "2454"
	}
	dial := net.JoinHostPort(PrimaryHostname, port)
	hash := sha256.Sum256([]byte("dropo-moscow-v1\x00hysteria2\x00" + key))
	quic := url.URL{Scheme: "hysteria2", User: url.User(base64.RawURLEncoding.EncodeToString(hash[:])), Host: dial,
		Fragment: "Москва · Hysteria 2", RawQuery: url.Values{"sni": {PrimaryHostname}, "alpn": {"h3"}}.Encode()}
	tcp := url.URL{Scheme: "vless", User: url.User(key), Host: dial, Fragment: "Москва · TCP/REALITY",
		RawQuery: url.Values{"security": {"reality"}, "sni": {PrimaryHostname}, "type": {"tcp"}, "encryption": {"none"},
			"fp": {"chrome"}, "pbk": {moscowPublicKey}, "sid": {moscowShortID}}.Encode()}
	primary.Host, primary.Fragment = PrimaryHostname+":443", "Москва · XHTTP"
	first := []DirectReserve{
		{ID: MoscowCandidateID(id, XHTTP), Name: primary.Fragment, URI: primary.String(), Ingress: XHTTP},
		{ID: MoscowCandidateID(id, Reality), Name: tcp.Fragment, URI: tcp.String(), Ingress: Reality},
		{ID: MoscowCandidateID(id, Hysteria), Name: quic.Fragment, URI: quic.String(), Ingress: Hysteria},
	}
	regional := DirectReserves(id, raw, now)
	second := make([]DirectReserve, 0, len(regional))
	for _, method := range []string{XHTTP, Reality, Hysteria} {
		for _, route := range regional {
			if route.Ingress != method {
				continue
			}
			u, _ := url.Parse(route.URI)
			publicPort := regionalEndpointFor(id).port + 10
			if method == XHTTP {
				publicPort += 10
			}
			u.Host = net.JoinHostPort(SecondaryHostname, strconv.Itoa(publicPort))
			query := u.Query()
			query.Set("sni", SecondaryHostname)
			// For XHTTP the encrypted HTTP authority still names the regional handler.
			u.RawQuery = query.Encode()
			transport := route.Name[strings.LastIndex(route.Name, " · ")+len(" · "):]
			u.Fragment = "Москва 2 · " + transport
			second = append(second, DirectReserve{ID: SecondaryCandidateID(id, method), Name: u.Fragment, URI: u.String(), Ingress: method})
		}
	}
	if AssignedSecond(raw) {
		return append(second, first...)
	}
	return append(first, second...)
}

func DirectReserves(id, raw string, now time.Time) []DirectReserve {
	if !IsPrimary(id) || Expired(id, raw, now) {
		return nil
	}
	primary, _ := url.Parse(raw)
	key := strings.ToLower(primary.User.Username())
	e := regionalEndpointFor(id)
	port := strconv.Itoa(e.port)
	tcpID, quicID, pool := id+ExtraSuffix, id+"-lv-quic", "free"
	var uuid, auth string
	if id == Free {
		lv := scopedKey("lv1", key)
		auth = base64.RawURLEncoding.EncodeToString(lv[:])
		uuid = keyUUID(regionalKey("vless", auth))
	} else {
		tcpID, quicID, pool = id+"-fi-tcp", id+ExtraSuffix, "boost"
		uuid = keyUUID(scopedKey("fi1", key))
		fi := regionalKey("hysteria2", uuid)
		auth = base64.RawURLEncoding.EncodeToString(fi[:])
	}

	name := RegionName(id)
	quic := url.URL{Scheme: "hysteria2", User: url.User(auth), Host: net.JoinHostPort(e.tlsName, port),
		Fragment: name + " · Hysteria 2", RawQuery: url.Values{"sni": {e.tlsName}, "alpn": {"h3"}}.Encode()}
	tcp := url.URL{Scheme: "vless", User: url.User(uuid), Host: net.JoinHostPort(e.tlsName, port),
		Fragment: name + " · TCP/REALITY",
		RawQuery: url.Values{"security": {"reality"}, "sni": {e.realityName}, "type": {"tcp"}, "encryption": {"none"},
			"fp": {"chrome"}, "pbk": {e.realityKey}, "sid": {e.shortID}}.Encode()}
	xhttp := url.URL{Scheme: "vless", User: url.User(uuid), Host: net.JoinHostPort(e.tlsName, "2446"),
		Fragment: name + " · XHTTP", RawQuery: url.Values{"security": {"tls"}, "sni": {e.tlsName}, "host": {e.tlsName},
			"type": {"xhttp"}, "encryption": {"none"}, "path": {"/managed/v1/" + pool}, "mode": {"auto"},
			"alpn": {"h2"}, "fp": {"chrome"}}.Encode()}
	hysteria := DirectReserve{ID: quicID, Name: quic.Fragment, URI: quic.String(), Ingress: Hysteria}
	reality := DirectReserve{ID: tcpID, Name: tcp.Fragment, URI: tcp.String(), Ingress: Reality}
	routes := []DirectReserve{hysteria, {ID: id + MainSuffix, Name: xhttp.Fragment, URI: xhttp.String(), Ingress: XHTTP}, reality}
	if id == Boost {
		routes[0], routes[2] = routes[2], routes[0]
	}
	return routes
}

func RegionName(id string) string {
	switch id {
	case Free:
		return "Dropo Free · Франция"
	case Boost:
		return "Dropo Boost · Финляндия"
	default:
		return ""
	}
}

func scopedKey(node, primary string) [32]byte {
	return sha256.Sum256([]byte("dropo-direct-reserve-v1\x00" + node + "\x00" + primary))
}

func regionalKey(transport, key string) [32]byte {
	return sha256.Sum256([]byte("dropo-regional-v1\x00" + transport + "\x00" + key))
}

func keyUUID(hash [32]byte) string {
	hash[6] = hash[6]&0x0f | 0x40
	hash[8] = hash[8]&0x3f | 0x80
	value := hex.EncodeToString(hash[:16])
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:32]
}

func RouteLabel(provider, ingress string) string {
	name := DisplayName(provider, Name(provider))
	if ingress == "residential-xhttp" {
		return name + " · Домашний резерв"
	}
	via := "Напрямую"
	method := ingress
	if strings.HasPrefix(method, "moscow2-") {
		via = "МСК 2"
		method = strings.TrimPrefix(method, "moscow2-")
	} else if strings.HasPrefix(method, "moscow-") {
		via = "МСК 1"
		method = strings.TrimPrefix(method, "moscow-")
	}
	switch method {
	case XHTTP:
		method = "XHTTP"
	case Reality:
		method = "TCP"
	case Hysteria:
		method = "Hysteria 2"
	}
	if method == "" {
		return name
	}
	return name + " · " + via + " · " + method
}
