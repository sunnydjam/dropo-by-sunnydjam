package main

import (
	"dropocore/ownedprofile"
	"encoding/json"
	"testing"
)

func TestProtectedDNSRegionMapping(t *testing.T) {
	s := []VPNSource{{ID: "random1", PublicCatalogID: ownedprofile.SecondaryCandidateID(ownedprofile.Free, ownedprofile.XHTTP)}, {ID: "random2", PublicCatalogID: ownedprofile.MoscowCandidateID(ownedprofile.Boost, ownedprofile.Reality)}, {ID: "ignored", PublicCatalogID: ownedprofile.Free, Disabled: true}, {ID: "unknown"}}
	var got map[string]string
	if json.Unmarshal([]byte(dnsSourceRegions(s)), &got) != nil || len(got) != 2 || got["vpn-source-random1"] != "fr" || got["vpn-source-random2"] != "fi" {
		t.Fatal(got)
	}
}
