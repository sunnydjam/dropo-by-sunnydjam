package dropoandroid

import core "dropocore"

// BuildAppleSingBoxConfig prepares the shared mobile state for an Apple packet
// tunnel and checks the VPN outbounds before the transport is started.
func BuildAppleSingBoxConfig(catalogDirectory string) string {
	return enforceBuiltVPNConfig(core.BuildAppleSingBoxConfig(catalogDirectory))
}
