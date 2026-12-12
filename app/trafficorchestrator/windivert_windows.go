//go:build windows

package trafficorchestrator

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winDivertNetworkLayer = 0
	winDivertShutdownBoth = 3
	winDivertQueueLength  = 0
	winDivertQueueTime    = 1
	winDivertQueueSize    = 2

	dropoQueueLength = 4096
	dropoQueueTimeMS = 512
	dropoQueueSize   = 8 * 1024 * 1024
	dropoBatchSize   = 16
	dropoPacketSize  = 65535

	maxWinDivertSendBatchPackets = 64
	maxWinDivertSendBatchBytes   = 4 * 1024 * 1024
)

var invalidWinDivertHandle = ^uintptr(0)

// WinDivertBackend is the only production owner of a WinDivert handle.
type WinDivertBackend struct {
	dll           *windows.LazyDLL
	handle        uintptr
	ownerMutex    windows.Handle
	procRecv      *windows.LazyProc
	procRecvEx    *windows.LazyProc
	procSend      *windows.LazyProc
	procSendEx    *windows.LazyProc
	procShutdown  *windows.LazyProc
	procClose     *windows.LazyProc
	opMu          sync.RWMutex
	closing       atomic.Bool
	relayFirewall bool
	closeOnce     sync.Once
	closeErr      error
	pending       []capturedPacket
	batchPackets  []byte
	batchAddrs    []PacketAddress
}

type capturedPacket struct {
	data    []byte
	address PacketAddress
}

func OpenWinDivertBackend(dllPath string) (*WinDivertBackend, error) {
	return OpenWinDivertBackendWithFilter(dllPath, winDivertCaptureFilter)
}

// OpenWinDivertBackendWithFilter opens the single production handle with one
// immutable capture scope. WinDivert does not mutate a filter on a live handle,
// so callers must provide the complete safe catalog scope for the session.
func OpenWinDivertBackendWithFilter(dllPath, captureFilter string) (*WinDivertBackend, error) {
	captureFilter = strings.TrimSpace(captureFilter)
	if captureFilter == "" {
		return nil, errors.New("WinDivert capture filter is empty")
	}
	if len(captureFilter) > maxWinDivertFilterLength {
		return nil, fmt.Errorf("WinDivert capture filter is too large: %d bytes", len(captureFilter))
	}
	dllPath, err := filepath.Abs(dllPath)
	if err != nil {
		return nil, fmt.Errorf("resolve WinDivert path: %w", err)
	}
	owner, err := acquireEngineOwnerMutex()
	if err != nil {
		return nil, err
	}
	backend := &WinDivertBackend{
		ownerMutex:   owner,
		batchPackets: make([]byte, dropoBatchSize*dropoPacketSize),
		batchAddrs:   make([]PacketAddress, dropoBatchSize),
	}
	cleanup := true
	defer func() {
		if cleanup {
			backend.releaseOwnerMutex()
		}
	}()

	backend.dll = windows.NewLazyDLL(dllPath)
	if err := backend.dll.Load(); err != nil {
		return nil, fmt.Errorf("load WinDivert DLL: %w", err)
	}
	procOpen := backend.dll.NewProc("WinDivertOpen")
	backend.procRecv = backend.dll.NewProc("WinDivertRecv")
	backend.procRecvEx = backend.dll.NewProc("WinDivertRecvEx")
	backend.procSend = backend.dll.NewProc("WinDivertSend")
	backend.procSendEx = backend.dll.NewProc("WinDivertSendEx")
	backend.procShutdown = backend.dll.NewProc("WinDivertShutdown")
	backend.procClose = backend.dll.NewProc("WinDivertClose")
	procSetParam := backend.dll.NewProc("WinDivertSetParam")
	for _, proc := range []*windows.LazyProc{procOpen, backend.procRecv, backend.procRecvEx, backend.procSend, backend.procSendEx, backend.procShutdown, backend.procClose, procSetParam} {
		if err := proc.Find(); err != nil {
			return nil, fmt.Errorf("resolve %s: %w", proc.Name, err)
		}
	}

	// Empty TCP ACKs and zero-length UDP packets cannot carry a protocol
	// fingerprint or an application handshake. Reject them in kernel space so
	// bulk downloads do not divert every ACK through user mode.
	filter, err := syscall.BytePtrFromString(captureFilter)
	if err != nil {
		return nil, err
	}
	handle, _, callErr := procOpen.Call(uintptr(unsafe.Pointer(filter)), winDivertNetworkLayer, 0, 0)
	if handle == 0 || handle == invalidWinDivertHandle {
		return nil, windowsCallError("WinDivertOpen", callErr)
	}
	backend.handle = handle
	if err := setWinDivertParam(procSetParam, handle, winDivertQueueLength, dropoQueueLength); err != nil {
		_ = backend.Close()
		return nil, err
	}
	if err := setWinDivertParam(procSetParam, handle, winDivertQueueTime, dropoQueueTimeMS); err != nil {
		_ = backend.Close()
		return nil, err
	}
	if err := setWinDivertParam(procSetParam, handle, winDivertQueueSize, dropoQueueSize); err != nil {
		_ = backend.Close()
		return nil, err
	}
	cleanup = false
	return backend, nil
}

func (b *WinDivertBackend) Receive(buffer []byte) (int, PacketAddress, error) {
	if b == nil || b.handle == 0 {
		return 0, PacketAddress{}, ErrBackendClosed
	}
	b.opMu.RLock()
	defer b.opMu.RUnlock()
	if b.closing.Load() {
		return 0, PacketAddress{}, ErrBackendClosed
	}
	if len(buffer) == 0 {
		return 0, PacketAddress{}, errors.New("receive buffer is empty")
	}
	if len(b.pending) > 0 {
		packet := b.pending[0]
		b.pending = b.pending[1:]
		if len(packet.data) > len(buffer) {
			return 0, PacketAddress{}, errors.New("queued packet exceeds receive buffer")
		}
		copy(buffer, packet.data)
		return len(packet.data), packet.address, nil
	}
	packetBuffer := b.batchPackets
	addresses := b.batchAddrs
	if len(packetBuffer) == 0 || len(addresses) == 0 {
		return 0, PacketAddress{}, errors.New("WinDivert batch buffers are not initialized")
	}
	var received uint32
	addressBytes := uint32(len(addresses)) * uint32(unsafe.Sizeof(PacketAddress{}))
	result, _, callErr := b.procRecvEx.Call(
		b.handle,
		uintptr(unsafe.Pointer(&packetBuffer[0])),
		uintptr(len(packetBuffer)),
		uintptr(unsafe.Pointer(&received)),
		0,
		uintptr(unsafe.Pointer(&addresses[0])),
		uintptr(unsafe.Pointer(&addressBytes)),
		0,
	)
	if result == 0 {
		if b.closing.Load() {
			return 0, PacketAddress{}, ErrBackendClosed
		}
		return 0, PacketAddress{}, windowsCallError("WinDivertRecv", callErr)
	}
	addressSize := uint32(unsafe.Sizeof(PacketAddress{}))
	if addressBytes == 0 || addressBytes%addressSize != 0 {
		return 0, PacketAddress{}, errors.New("WinDivertRecvEx returned an invalid address batch")
	}
	packetCount := int(addressBytes / addressSize)
	if packetCount > len(addresses) {
		return 0, PacketAddress{}, errors.New("WinDivertRecvEx exceeded the requested batch size")
	}
	offset := 0
	for index := 0; index < packetCount; index++ {
		packetLength, err := divertedPacketLength(packetBuffer[offset:int(received)])
		if err != nil || packetLength <= 0 || offset+packetLength > int(received) {
			return 0, PacketAddress{}, fmt.Errorf("decode WinDivert batch packet %d: %w", index, err)
		}
		b.pending = append(b.pending, capturedPacket{
			// This batch stays valid until all queued packets have been copied
			// into the caller's buffer and the next receive begins.
			data: packetBuffer[offset : offset+packetLength], address: addresses[index],
		})
		offset += packetLength
	}
	if offset != int(received) || len(b.pending) == 0 {
		return 0, PacketAddress{}, errors.New("WinDivertRecvEx returned an inconsistent packet batch")
	}
	packet := b.pending[0]
	b.pending = b.pending[1:]
	if len(packet.data) > len(buffer) {
		return 0, PacketAddress{}, errors.New("captured packet exceeds receive buffer")
	}
	copy(buffer, packet.data)
	return len(packet.data), packet.address, nil
}

func divertedPacketLength(packet []byte) (int, error) {
	if len(packet) < 1 {
		return 0, errors.New("empty packet")
	}
	switch packet[0] >> 4 {
	case 4:
		if len(packet) < 20 {
			return 0, errors.New("truncated IPv4 packet")
		}
		length := int(packet[2])<<8 | int(packet[3])
		if length < 20 {
			return 0, errors.New("invalid IPv4 total length")
		}
		return length, nil
	case 6:
		if len(packet) < 40 {
			return 0, errors.New("truncated IPv6 packet")
		}
		return 40 + (int(packet[4])<<8 | int(packet[5])), nil
	default:
		return 0, errors.New("unsupported IP version")
	}
}

func (b *WinDivertBackend) Send(packet []byte, address *PacketAddress) error {
	if b == nil || b.handle == 0 {
		return ErrBackendClosed
	}
	b.opMu.RLock()
	defer b.opMu.RUnlock()
	if b.closing.Load() {
		return ErrBackendClosed
	}
	if len(packet) == 0 || address == nil {
		return errors.New("packet and address are required")
	}
	var sent uint32
	result, _, callErr := b.procSend.Call(
		b.handle,
		uintptr(unsafe.Pointer(&packet[0])),
		uintptr(len(packet)),
		uintptr(unsafe.Pointer(&sent)),
		uintptr(unsafe.Pointer(address)),
	)
	if result == 0 {
		return windowsCallError("WinDivertSend", callErr)
	}
	if int(sent) != len(packet) {
		return fmt.Errorf("WinDivertSend sent %d of %d bytes", sent, len(packet))
	}
	return nil
}

// SendBatch uses WinDivertSendEx's documented packet-batch representation:
// concatenated IP packets plus one address record per packet. This keeps an
// exact multi-packet strategy ordered while returning to Receive quickly so
// unrelated direct handshakes are not held behind dozens of driver syscalls.
func (b *WinDivertBackend) SendBatch(packets [][]byte, addresses []PacketAddress) error {
	if b == nil || b.handle == 0 {
		return ErrBackendClosed
	}
	b.opMu.RLock()
	defer b.opMu.RUnlock()
	if b.closing.Load() {
		return ErrBackendClosed
	}
	if len(packets) == 0 || len(packets) != len(addresses) {
		return errors.New("packet batch and address batch must have equal non-zero length")
	}
	if len(packets) > maxWinDivertSendBatchPackets {
		return fmt.Errorf("packet batch exceeds %d packets", maxWinDivertSendBatchPackets)
	}
	total := 0
	for index, packet := range packets {
		if len(packet) == 0 || len(packet) > dropoPacketSize {
			return fmt.Errorf("packet batch item %d has invalid length %d", index, len(packet))
		}
		if total > maxWinDivertSendBatchBytes-len(packet) {
			return fmt.Errorf("packet batch exceeds %d bytes", maxWinDivertSendBatchBytes)
		}
		total += len(packet)
	}
	buffer := make([]byte, 0, total)
	for _, packet := range packets {
		buffer = append(buffer, packet...)
	}
	var sent uint32
	addressBytes := uintptr(len(addresses)) * unsafe.Sizeof(PacketAddress{})
	result, _, callErr := b.procSendEx.Call(
		b.handle,
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		uintptr(unsafe.Pointer(&sent)),
		0,
		uintptr(unsafe.Pointer(&addresses[0])),
		addressBytes,
		0,
	)
	if result == 0 {
		return windowsCallError("WinDivertSendEx", callErr)
	}
	if int(sent) != len(buffer) {
		return fmt.Errorf("WinDivertSendEx sent %d of %d bytes", sent, len(buffer))
	}
	return nil
}

func (b *WinDivertBackend) Close() error {
	if b == nil {
		return nil
	}
	b.closeOnce.Do(func() {
		handle := b.handle
		b.closing.Store(true)
		if handle != 0 {
			_, _, _ = b.procShutdown.Call(handle, winDivertShutdownBoth)
			b.opMu.Lock() // wait for the shutdown receive/send calls before closing the native handle
			result, _, callErr := b.procClose.Call(handle)
			b.opMu.Unlock()
			if result == 0 {
				b.closeErr = windowsCallError("WinDivertClose", callErr)
			}
		}
		if b.relayFirewall {
			b.closeErr = errors.Join(b.closeErr, configureRelayFirewall(RelayPorts{}))
		}
		b.releaseOwnerMutex()
	})
	return b.closeErr
}

func setWinDivertParam(proc *windows.LazyProc, handle uintptr, parameter, value uintptr) error {
	result, _, callErr := proc.Call(handle, parameter, value)
	if result == 0 {
		return windowsCallError("WinDivertSetParam", callErr)
	}
	return nil
}

func acquireEngineOwnerMutex() (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(`Global\DropoTrafficOrchestrator`)
	if err != nil {
		return 0, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	// The name stays occupied while this process holds its handle. Unlike
	// ownership of a waited mutex, this lifetime is independent of Go's OS thread.
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		return 0, errors.New("another Dropo traffic engine already owns WinDivert")
	}
	if err != nil {
		return 0, fmt.Errorf("create traffic engine mutex: %w", err)
	}
	return handle, nil
}

func (b *WinDivertBackend) releaseOwnerMutex() {
	if b.ownerMutex == 0 {
		return
	}
	_ = windows.CloseHandle(b.ownerMutex)
	b.ownerMutex = 0
}

func windowsCallError(operation string, err error) error {
	if err == nil || errors.Is(err, windows.ERROR_SUCCESS) {
		return errors.New(operation + " failed")
	}
	return fmt.Errorf("%s: %w", operation, err)
}

var _ PacketBackend = (*WinDivertBackend)(nil)
