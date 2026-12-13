//go:build windows

package main

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func vpnPhysicalUplink() string {
	id, index := residentialPhysicalNetworkMatching(func(i uint32) bool {
		row := windows.MibIfRow2{InterfaceIndex: i}
		const hardwareInterface = 1 // MIB_IF_ROW2.InterfaceAndOperStatusFlags.HardwareInterface
		return windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row) == nil &&
			row.InterfaceAndOperStatusFlags&hardwareInterface != 0
	})
	if index == 0 {
		return ""
	}
	// A Wi-Fi reconnect can reuse the same GUID and interface. LastChange
	// distinguishes that case even if Windows coalesced the down/up events.
	// This opaque key lives only for this monitor and is never logged.
	row := windows.MibIfRow{Index: index}
	_ = windows.GetIfEntry(&row)
	return fmt.Sprintf("%s/%d/%d", id.String(), index, row.LastChange)
}
