package dropoandroid

import (
	core "dropocore"
	"net"
	"net/netip"
	"runtime"
	"syscall"

	"github.com/sagernet/sing-box/experimental/libbox"
)

// BuildAppleSingBoxConfig prepares the shared mobile state for an Apple packet
// tunnel and checks the VPN outbounds before the transport is started.
func BuildAppleSingBoxConfig(catalogDirectory string) string {
	return enforceBuiltVPNConfig(core.BuildAppleSingBoxConfig(catalogDirectory))
}

func SetAppleCatalogDirectory(directory string) {
	core.SetAppleCatalogDirectory(directory)
}

func SetupAppleTunnel(options *SetupOptions) error {
	return setupRuntime(options, runtime.GOOS == "ios")
}

func PrepareAppleTunnelConfig(content, catalogDirectory string) (string, error) {
	return core.AppleTunnelConfig(content, catalogDirectory)
}

// AppleTunnelFileDescriptor returns the socket provisioned by Network Extension.
// libbox duplicates it before taking ownership of the tunnel.
func AppleTunnelFileDescriptor() int32 {
	return libbox.GetTunnelFileDescriptor()
}

func AppleNetworkInterfaces() (NetworkInterfaceIterator, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var result []*NetworkInterface
	for _, iface := range interfaces {
		addresses, err := iface.Addrs()
		if err != nil {
			continue // The interface can disappear during a handover.
		}
		var prefixes []string
		for _, address := range addresses {
			if prefix, err := netip.ParsePrefix(address.String()); err == nil {
				prefixes = append(prefixes, prefix.String())
			}
		}
		result = append(result, &NetworkInterface{
			Index:     int32(iface.Index),
			MTU:       int32(iface.MTU),
			Name:      iface.Name,
			Addresses: &sliceStringIterator{values: prefixes},
			Flags:     appleInterfaceFlags(iface.Flags),
			Type:      InterfaceTypeOther,
		})
	}
	return &appleInterfaceIterator{remaining: result}, nil
}

func appleInterfaceFlags(flags net.Flags) int32 {
	// libbox expects native IFF_* flags from the platform adapter.
	mapping := [...]struct {
		flag  net.Flags
		value int32
	}{
		{net.FlagUp, syscall.IFF_UP},
		{net.FlagBroadcast, syscall.IFF_BROADCAST},
		{net.FlagLoopback, syscall.IFF_LOOPBACK},
		{net.FlagPointToPoint, syscall.IFF_POINTOPOINT},
		{net.FlagMulticast, syscall.IFF_MULTICAST},
		{net.FlagRunning, syscall.IFF_RUNNING},
	}
	var result int32
	for _, entry := range mapping {
		if flags&entry.flag != 0 {
			result |= entry.value
		}
	}
	return result
}

type appleInterfaceIterator struct {
	remaining []*NetworkInterface
}

func (i *appleInterfaceIterator) HasNext() bool {
	return len(i.remaining) > 0
}

func (i *appleInterfaceIterator) Next() *NetworkInterface {
	if !i.HasNext() {
		return nil
	}
	item := i.remaining[0]
	i.remaining = i.remaining[1:]
	return item
}

func InstallAppleSourcePlan(config, plan string) bool {
	return core.InstallAppleSourcePlan(config, plan)
}
func AppleRouteSnapshot() string { return core.AppleRouteSnapshot() }
