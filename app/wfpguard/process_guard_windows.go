//go:build windows && amd64

package wfpguard

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	persistentObject = 1
	filterBlock      = 0x1001
	filterPermit     = 0x1002
	valueUint8       = 1
	valueUint32      = 3
	valueUint64      = 4
	valueByteBlob    = 12
	matchEqual       = 0
	matchNoFlags     = 8
	flagLoopback     = 1
	maxGuardFilters  = 512
)

var (
	addProcessProvider    = fwpuclnt.NewProc("FwpmProviderAdd0")
	addProcessSubLayer    = fwpuclnt.NewProc("FwpmSubLayerAdd0")
	addProcessFilter      = fwpuclnt.NewProc("FwpmFilterAdd0")
	deleteProcessFilter   = fwpuclnt.NewProc("FwpmFilterDeleteByKey0")
	deleteProcessProvider = fwpuclnt.NewProc("FwpmProviderDeleteByKey0")
	deleteProcessSubLayer = fwpuclnt.NewProc("FwpmSubLayerDeleteByKey0")
	getProcessAppID       = fwpuclnt.NewProc("FwpmGetAppIdFromFileName0")
	createProcessEnum     = fwpuclnt.NewProc("FwpmFilterCreateEnumHandle0")
	enumProcessFilters    = fwpuclnt.NewProc("FwpmFilterEnum0")
	closeProcessEnum      = fwpuclnt.NewProc("FwpmFilterDestroyEnumHandle0")
	processGuardProvider  = windows.GUID{Data1: 0x756a5153, Data2: 0xa303, Data3: 0x4e3c, Data4: [8]byte{0x95, 0x05, 0x3f, 0xbb, 0x95, 0xea, 0xd6, 0x4f}}
	processGuardSubLayer  = windows.GUID{Data1: 0x04e12180, Data2: 0xbf11, Data3: 0x4785, Data4: [8]byte{0xa0, 0xe9, 0x45, 0x33, 0x6a, 0x19, 0x76, 0x42}}
	guardConnectLayers    = [...]windows.GUID{
		{Data1: 0xc38d57d1, Data2: 0x05a7, Data3: 0x4c33, Data4: [8]byte{0x90, 0x4f, 0x7f, 0xbc, 0xee, 0xe6, 0x0e, 0x82}},
		{Data1: 0x4a72393b, Data2: 0x319f, Data3: 0x44bc, Data4: [8]byte{0x84, 0xc3, 0xba, 0x54, 0xdc, 0xb3, 0xb6, 0xb4}},
	}
	guardAppCondition       = windows.GUID{Data1: 0xd78e1e87, Data2: 0x8644, Data3: 0x4ea5, Data4: [8]byte{0x94, 0x37, 0xd8, 0x09, 0xec, 0xef, 0xc9, 0x71}}
	guardInterfaceCondition = windows.GUID{Data1: 0x4cd62a49, Data2: 0x59c3, Data3: 0x4969, Data4: [8]byte{0xb7, 0xf3, 0xbd, 0xa5, 0xd3, 0x28, 0x90, 0xa4}}
	guardFlagsCondition     = windows.GUID{Data1: 0x632ce23b, Data2: 0x5167, Data3: 0x435c, Data4: [8]byte{0x86, 0xd7, 0xe9, 0x03, 0x68, 0x4a, 0xa8, 0x0c}}
)

type processFilterCondition struct {
	Key   windows.GUID
	Match uint32
	Value fwpValue0
}

type processFilter struct {
	fwpmFilter0Prefix
	Context         [2]uint64
	Reserved        *windows.GUID
	ID              uint64
	EffectiveWeight fwpValue0
}

type processFilterEnum struct {
	Provider   *windows.GUID
	Layer      windows.GUID
	EnumType   uint32
	Flags      uint32
	Context    uintptr
	Count      uint32
	Conditions *processFilterCondition
	ActionMask uint32
	Callout    *windows.GUID
}

// ReplaceProcessGuard is for a trusted local caller with independently
// resolved application paths and tunnel interfaces. It does not authenticate
// IPC, discover applications, or grant a browser-wide escape exception.
// The empty application list removes only the filters in our sublayer.
func ReplaceProcessGuard(paths []string, tunnelLUIDs []uint64) error {
	if len(paths) > 64 || len(tunnelLUIDs) > 3 {
		return errors.New("process guard scope exceeds its bounds")
	}
	luids := slices.Clone(tunnelLUIDs)
	slices.Sort(luids)
	luids = slices.Compact(luids)
	if slices.Contains(luids, uint64(0)) {
		return errors.New("process guard tunnel interface must be verified")
	}
	var engine windows.Handle
	status, _, _ := fwpmEngineOpen.Call(0, rpcCAuthnWinnt, 0, 0, uintptr(unsafe.Pointer(&engine)))
	if err := wfpStatus("open process guard", status); err != nil {
		return err
	}
	defer fwpmEngineClose.Call(uintptr(engine))
	if err := wfpStatus("begin process guard transaction", callWFP(fwpmTransactionBegin, uintptr(engine), 0)); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			fwpmTransactionAbort.Call(uintptr(engine))
		}
	}()
	keys, err := processGuardFilterKeys(engine)
	if err != nil {
		return err
	}
	for _, key := range keys {
		status, _, _ := deleteProcessFilter.Call(uintptr(engine), uintptr(unsafe.Pointer(&key)))
		if err := wfpStatus("delete owned process filter", status); err != nil {
			return err
		}
	}
	if len(paths) != 0 {
		if err := ensureProcessGuardObjects(engine); err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, path := range paths {
			id, err := appIDForProcessGuard(path)
			if err != nil {
				return err
			}
			if seen[string(id)] {
				continue
			}
			seen[string(id)] = true
			for _, layer := range guardConnectLayers {
				if err := installProcessGuardFilter(engine, layer, id, 0); err != nil {
					return err
				}
				for _, luid := range luids {
					if err := installProcessGuardFilter(engine, layer, id, luid); err != nil {
						return err
					}
				}
			}
		}
	}
	if len(paths) == 0 {
		if err := removeProcessGuardObjects(engine); err != nil {
			return err
		}
	}
	if err := wfpStatus("commit process guard transaction", callWFP(fwpmTransactionCommit, uintptr(engine))); err != nil {
		return err
	}
	committed = true
	return nil
}

func removeProcessGuardObjects(engine windows.Handle) error {
	info, err := readSubLayer(engine, processGuardSubLayer)
	if err == nil {
		if info.ProviderKey != processGuardProvider {
			return errors.New("refuse to remove another WFP provider's sublayer")
		}
		status, _, _ := deleteProcessSubLayer.Call(uintptr(engine), uintptr(unsafe.Pointer(&processGuardSubLayer)))
		if err := wfpStatus("delete owned process guard sublayer", status); err != nil {
			return err
		}
	} else if !errors.Is(err, syscall.Errno(0x80320007)) {
		return err
	}
	status, _, _ := deleteProcessProvider.Call(uintptr(engine), uintptr(unsafe.Pointer(&processGuardProvider)))
	if status == 0x80320005 {
		return nil
	}
	return wfpStatus("delete owned process guard provider", status)
}

func ensureProcessGuardObjects(engine windows.Handle) error {
	name, _ := windows.UTF16PtrFromString("Dropo Protected Applications")
	provider := fwpmProvider0{Key: processGuardProvider, Display: fwpmDisplayData0{Name: name}, Flags: persistentObject}
	status, _, _ := addProcessProvider.Call(uintptr(engine), uintptr(unsafe.Pointer(&provider)), 0)
	runtime.KeepAlive(name)
	if status != 0 && status != 0x80320009 {
		return wfpStatus("add process guard provider", status)
	}
	sublayer := fwpmSubLayer0{Key: processGuardSubLayer, Display: provider.Display, Flags: persistentObject, ProviderKey: &processGuardProvider, Weight: 0xff00}
	status, _, _ = addProcessSubLayer.Call(uintptr(engine), uintptr(unsafe.Pointer(&sublayer)), 0)
	runtime.KeepAlive(name)
	if status != 0 && status != 0x80320009 {
		return wfpStatus("add process guard sublayer", status)
	}
	info, err := readSubLayer(engine, processGuardSubLayer)
	if err != nil {
		return err
	}
	if info.ProviderKey != processGuardProvider || info.Flags&persistentObject == 0 || info.Weight != sublayer.Weight {
		return errors.New("existing process guard sublayer has unexpected ownership or lifetime")
	}
	return nil
}

func appIDForProcessGuard(path string) ([]byte, error) {
	if len(path) > 4096 || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 ||
		!strings.EqualFold(filepath.Ext(path), ".exe") {
		return nil, errors.New("invalid executable path for process guard")
	}
	utf16Path, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var native *fwpByteBlob
	status, _, _ := getProcessAppID.Call(uintptr(unsafe.Pointer(utf16Path)), uintptr(unsafe.Pointer(&native)))
	if err := wfpStatus("resolve WFP application path", status); err != nil {
		return nil, err
	}
	if native == nil {
		return nil, errors.New("empty WFP application identity")
	}
	defer freeWFP(unsafe.Pointer(native))
	id, err := copyProviderData(*native)
	if err != nil || len(id) == 0 {
		return nil, fmt.Errorf("invalid WFP application identity: %v", err)
	}
	return id, nil
}

func installProcessGuardFilter(engine windows.Handle, layer windows.GUID, appID []byte, luid uint64) error {
	blob := fwpByteBlob{Size: uint32(len(appID)), Data: &appID[0]}
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(&blob)
	pin.Pin(&luid)
	pin.Pin(&appID[0])
	conditions := []processFilterCondition{{Key: guardAppCondition, Match: matchEqual,
		Value: fwpValue0{Type: valueByteBlob, Value: uintptr(unsafe.Pointer(&blob))}}}
	action, weight := uint32(filterBlock), uintptr(4)
	if luid == 0 {
		conditions = append(conditions, processFilterCondition{Key: guardFlagsCondition, Match: matchNoFlags,
			Value: fwpValue0{Type: valueUint32, Value: flagLoopback}})
	} else {
		conditions = append(conditions, processFilterCondition{Key: guardInterfaceCondition, Match: matchEqual,
			Value: fwpValue0{Type: valueUint64, Value: uintptr(unsafe.Pointer(&luid))}})
		action, weight = filterPermit, 12
	}
	pin.Pin(&conditions[0])
	name, _ := windows.UTF16PtrFromString("Dropo protected application")
	filter := processFilter{fwpmFilter0Prefix: fwpmFilter0Prefix{
		Key: processFilterKey(layer, appID, luid), Display: fwpmDisplayData0{Name: name},
		Flags: persistentObject, ProviderKey: &processGuardProvider, LayerKey: layer, SubLayerKey: processGuardSubLayer,
		Weight: fwpValue0{Type: valueUint8, Value: weight}, NumFilterConditions: uint32(len(conditions)),
		FilterConditions: uintptr(unsafe.Pointer(&conditions[0])), Action: fwpmAction0{Type: action},
	}}
	status, _, _ := addProcessFilter.Call(uintptr(engine), uintptr(unsafe.Pointer(&filter)), 0, 0)
	runtime.KeepAlive(appID)
	runtime.KeepAlive(&blob)
	runtime.KeepAlive(&luid)
	runtime.KeepAlive(conditions)
	return wfpStatus("add scoped process filter", status)
}

func processFilterKey(layer windows.GUID, appID []byte, luid uint64) windows.GUID {
	data := append([]byte(layer.String()), appID...)
	data = binary.LittleEndian.AppendUint64(data, luid)
	sum := sha256.Sum256(data)
	return windows.GUID{Data1: binary.BigEndian.Uint32(sum[:4]), Data2: binary.BigEndian.Uint16(sum[4:6]),
		Data3: binary.BigEndian.Uint16(sum[6:8]), Data4: [8]byte(sum[8:16])}
}

func processGuardFilterKeys(engine windows.Handle) ([]windows.GUID, error) {
	var result []windows.GUID
	for _, layer := range guardConnectLayers {
		keys, err := processGuardLayerFilters(engine, layer)
		if err != nil {
			return nil, err
		}
		result = append(result, keys...)
	}
	return result, nil
}

func processGuardLayerFilters(engine windows.Handle, layer windows.GUID) ([]windows.GUID, error) {
	template := processFilterEnum{Provider: &processGuardProvider, Layer: layer, ActionMask: 0xffffffff}
	var handle windows.Handle
	status, _, _ := createProcessEnum.Call(uintptr(engine), uintptr(unsafe.Pointer(&template)), uintptr(unsafe.Pointer(&handle)))
	if syscall.Errno(status) == syscall.Errno(0x80320005) {
		return nil, nil // A fresh machine has no Dropo provider yet.
	}
	if err := wfpStatus("enumerate process scope", status); err != nil {
		return nil, err
	}
	defer closeProcessEnum.Call(uintptr(engine), uintptr(handle))
	var entries **fwpmFilter0Prefix
	var count uint32
	status, _, _ = enumProcessFilters.Call(uintptr(engine), uintptr(handle), maxGuardFilters+1,
		uintptr(unsafe.Pointer(&entries)), uintptr(unsafe.Pointer(&count)))
	if err := wfpStatus("read process filters", status); err != nil {
		return nil, err
	}
	if entries != nil {
		defer freeWFP(unsafe.Pointer(entries))
	}
	if count > maxGuardFilters || (entries == nil && count != 0) {
		return nil, errors.New("invalid process guard filter inventory")
	}
	keys := make([]windows.GUID, 0, count)
	for _, entry := range unsafe.Slice(entries, count) {
		if entry == nil || entry.ProviderKey == nil || *entry.ProviderKey != processGuardProvider ||
			entry.SubLayerKey != processGuardSubLayer || entry.LayerKey != layer {
			return nil, errors.New("unexpected filter in process guard inventory")
		}
		keys = append(keys, entry.Key)
	}
	return keys, nil
}
