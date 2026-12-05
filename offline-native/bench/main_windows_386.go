package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	gameImageBase = 0x400000
	gameImageSize = 0xc6e000
	gameTimestamp = 0x69ebfe4d

	tcpSite        = 0x560440
	tcpErrorPath   = 0x560460
	udpSite        = 0x560213
	udpErrorPath   = 0x560243
	dnsEntry       = 0x4eac90
	internetSite   = 0x52a47b
	loopbackSite   = 0x768b2d
	connectImport  = 0xcee81c
	socketObject   = 0x750000
	socketVTable   = 0x751000
	socketCallback = 0x752000
	callbackResult = 0x753000
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: bench prepare TEST_EXE | renderer ORIGINAL_DLL | patch PATCHED_DLL | redirect TRACE_RENDERER_DLL | trace TRACE_DLL")
	}
	switch args[0] {
	case "prepare":
		return prepareFixture(args[1])
	case "renderer":
		return checkRenderer(args[1])
	case "patch":
		return checkOfflinePatch(args[1], false)
	case "redirect":
		return checkOfflinePatch(args[1], true)
	case "trace":
		return checkTrace(args[1])
	default:
		return fmt.Errorf("unknown mode %q", args[0])
	}
}

// The fixture provides the addresses and Windows calling conventions expected
// by the real renderer initializer. No game executable is launched here.
func prepareFixture(target string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	code, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	image, err := pe.NewFile(bytes.NewReader(code))
	if err != nil {
		return err
	}
	defer image.Close()
	header := image.OptionalHeader.(*pe.OptionalHeader32)
	peOffset := binary.LittleEndian.Uint32(code[0x3c:])
	optional := code[peOffset+24:]
	nextSection := int(image.SizeOfOptionalHeader) + int(image.NumberOfSections)*40
	if int(peOffset)+24+nextSection+40 > int(header.SizeOfHeaders) ||
		header.SizeOfImage > 0x4ea000 || header.ImageBase != gameImageBase {
		return errors.New("built fixture overlaps the required game addresses")
	}

	newSection := optional[nextSection : nextSection+40]
	clear(newSection)
	copy(newSection, ".fixture")
	binary.LittleEndian.PutUint32(newSection[8:], gameImageSize-header.SizeOfImage)
	binary.LittleEndian.PutUint32(newSection[12:], header.SizeOfImage)
	binary.LittleEndian.PutUint32(newSection[36:], 0xc0000080) // writable, uninitialized data
	binary.LittleEndian.PutUint16(code[peOffset+6:], image.NumberOfSections+1)
	binary.LittleEndian.PutUint32(code[peOffset+8:], gameTimestamp)
	binary.LittleEndian.PutUint32(optional[56:], gameImageSize)
	binary.LittleEndian.PutUint16(optional[70:], header.DllCharacteristics&^0x40) // fixed x86 import addresses
	return os.WriteFile(target, code, 0600)
}

func checkRenderer(path string) error {
	renderer, err := syscall.LoadDLL(path)
	if err != nil {
		return err
	}
	defer renderer.Release()
	return callRendererVersion(renderer)
}

func callRendererVersion(renderer *syscall.DLL) error {
	version, err := renderer.FindProc("D3DXCheckVersion")
	if err != nil {
		return err
	}
	match, _, _ := version.Call(32, 43)
	mismatch, _, _ := version.Call(32, 44)
	if match == 0 || mismatch != 0 {
		return fmt.Errorf("D3DXCheckVersion returned %d for the valid version and %d for an unsupported version", match, mismatch)
	}
	fmt.Println("PASS D3DXCheckVersion accepts SDK 43 and rejects SDK 44")
	return nil
}

func checkOfflinePatch(path string, redirect bool) error {
	base, _, err := kernel.NewProc("GetModuleHandleW").Call(0)
	if base == 0 {
		return err
	}
	if base != gameImageBase {
		return fmt.Errorf("fixture image is mapped at %#x, expected %#x", base, gameImageBase)
	}
	if err := seedFixture(base); err != nil {
		return err
	}
	renderer, err := syscall.LoadDLL(path)
	if err != nil {
		return err
	}
	defer renderer.Release()
	if err := callRendererVersion(renderer); err != nil {
		return err
	}

	tcp, _, _ := syscall.SyscallN(base + tcpSite)
	if tcp != 10061 {
		return fmt.Errorf("external TCP reported %d, expected WSAECONNREFUSED", tcp)
	}
	fmt.Println("PASS external TCP takes the refusal path")

	udp, _, _ := syscall.SyscallN(base+udpSite-6, 0, 0, 0, 0)
	callback, err := readWord(base + callbackResult)
	if err != nil {
		return err
	}
	if udp != 0xffffffff || callback != 10061 {
		return fmt.Errorf("UDP returned %#x and its error handler received %d", udp, callback)
	}
	fmt.Println("PASS UDP returns SOCKET_ERROR and reports WSAECONNREFUSED to the callback")

	host, _, _ := syscall.SyscallN(base+dnsEntry, 0)
	if host != 0xffffffff {
		return fmt.Errorf("hostname lookup returned %#x, expected INADDR_NONE", host)
	}
	fmt.Println("PASS hostname lookup returns INADDR_NONE")

	// The guarded tail writes the BOOL to AL, so only its low byte is defined.
	internet, _, _ := syscall.SyscallN(base+internetSite-6, 0)
	if byte(internet) != 0 {
		return fmt.Errorf("internet check returned %#x, expected FALSE", internet)
	}
	fmt.Println("PASS internet check reports offline")
	if !redirect {
		if err := checkLauncherConnectionStatus(base); err != nil {
			return err
		}
	}
	if redirect {
		if err := checkLoopbackRedirect(base); err != nil {
			return err
		}
	}
	return checkLoopback(base)
}

func checkLoopbackRedirect(base uintptr) error {
	winsock := syscall.NewLazyDLL("ws2_32.dll").NewProc("connect")
	var actual uintptr
	callback := syscall.NewCallback(func(socket, address, length uintptr) uintptr {
		actual = address
		if socket != 42 || length != 16 {
			return 0
		}
		header, err := readWord(address)
		if err != nil {
			return 0
		}
		return uintptr(header >> 16)
	})
	if err := writeMemory(connectImport, pointerAfter(nil, callback)); err != nil {
		return err
	}
	for _, trial := range []struct {
		request, expected uint16
		address           byte
	}{
		{3216, 43219, 1},
		{43219, 43219, 1},
		{3216, 3216, 2},
	} {
		addr := [16]byte{syscall.AF_INET}
		binary.BigEndian.PutUint16(addr[2:4], trial.request)
		copy(addr[4:8], []byte{127, 0, 0, trial.address})
		pointer := uintptr(unsafe.Pointer(&addr[0]))
		result, _, _ := syscall.SyscallN(base+loopbackSite-12, 42, uintptr(unsafe.Pointer(&addr[0])), 16)
		shouldCopy := trial.request != trial.expected
		if result != uintptr(binary.BigEndian.Uint16([]byte{byte(trial.expected), byte(trial.expected >> 8)})) ||
			(actual != pointer) != shouldCopy || binary.BigEndian.Uint16(addr[2:4]) != trial.request {
			return fmt.Errorf("incorrect trace redirect for 127.0.0.%d:%d", trial.address, trial.request)
		}
	}
	fmt.Println("PASS only the EA app endpoint is routed through the diagnostic listener")
	return writeMemory(connectImport, pointerAfter(nil, winsock.Addr()))
}

func seedFixture(base uintptr) error {
	// These are the inputs and continuation stubs for the guarded patch
	// sites, which are populated by the game's unpacker above its on-disk PE.
	code := []struct {
		rva  uintptr
		body []byte
	}{
		{tcpSite, []byte{0x8b, 0x96, 0xac, 0xfe, 0xff, 0xff, 0x6a, 0x1c, 0x8d, 0x8e, 0xcc, 0xfe, 0xff, 0xff, 0x51, 0x52, 0xff, 0x15, 0x1c, 0xe8, 0xce, 0}},
		{tcpErrorPath, []byte{0x3d, 0x33, 0x27, 0, 0, 0x74, 0x10, 0x3d, 0x34, 0x27, 0, 0, 0xc3}},
		{udpSite, []byte{0x53, 0x6a, 0x1c, 0x51, 0x6a, 0, 0x50, 0x8b, 0x86, 0xac, 0xfe, 0xff, 0xff, 0x52, 0x50, 0xff, 0x15, 0x38, 0xe8, 0xce, 0, 0x8b, 0xd8, 0x85, 0xdb, 0x7d, 0x21}},
		{udpErrorPath, []byte{0x8b, 0x97, 0xdc, 0, 0, 0, 0x50, 0x8b, 0xce, 0xff, 0xd2, 0x5f, 0x8b, 0xc3, 0x5b, 0x5e, 0xc2, 0x10, 0}},
		{udpSite - 6, pointerAfter([]byte{0x56, 0xbe}, base+socketObject+0x15c)},
		{socketObject, pointerAfter(nil, base+socketVTable)},
		{socketVTable + 0xdc, pointerAfter(nil, base+socketCallback)},
		{socketCallback, append(pointerAfter([]byte{0x8b, 0x44, 0x24, 4, 0xa3}, base+callbackResult), 0xc2, 8, 0)},
		{dnsEntry, []byte{0x8b, 0x44, 0x24, 4, 0x50, 0xff, 0x15, 0x0c, 0xe8, 0xce, 0, 0x85, 0xc0, 0x74, 8}},
		{internetSite - 6, []byte{0x6a, 0, 0x6a, 0, 0x6a, 0, 0xff, 0x15, 0xdc, 0xe7, 0xce, 0, 0x85, 0xc0, 0x0f, 0x95, 0xc0, 0xc2, 4, 0}},
		{loopbackSite - 12, []byte{0xff, 0x74, 0x24, 0x0c, 0xff, 0x74, 0x24, 0x0c, 0xff, 0x74, 0x24, 0x0c}},
		{loopbackSite, []byte{0xff, 0x15, 0x1c, 0xe8, 0xce, 0, 0x85, 0xc0, 0x75, 0x4e, 0xc2, 0x0c, 0}},
		{loopbackSite + 10 + 0x4e, []byte{0xc2, 0x0c, 0}},
	}
	connect := syscall.NewLazyDLL("ws2_32.dll").NewProc("connect")
	if err := connect.Find(); err != nil {
		return err
	}
	if err := writeMemory(connectImport, pointerAfter(nil, connect.Addr())); err != nil {
		return err
	}
	for _, region := range code {
		if err := writeMemory(base+region.rva, region.body); err != nil {
			return err
		}
	}
	if err := seedLauncherConnectionStatus(base); err != nil {
		return err
	}
	for _, rva := range []uintptr{dnsEntry, internetSite, tcpSite, socketCallback, loopbackSite} {
		var old uint32
		ok, _, err := kernel.NewProc("VirtualProtect").Call(base+(rva&^0xfff), 4096, 0x20, uintptr(unsafe.Pointer(&old)))
		if ok == 0 {
			return err
		}
	}
	return nil
}

func pointerAfter(prefix []byte, address uintptr) []byte {
	return binary.LittleEndian.AppendUint32(prefix, uint32(address))
}

func writeMemory(address uintptr, data []byte) error {
	ok, _, err := kernel.NewProc("WriteProcessMemory").Call(^uintptr(0), address, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0)
	if ok == 0 {
		return fmt.Errorf("write fixture memory at %#x: %w", address, err)
	}
	return nil
}

func readWord(address uintptr) (uint32, error) {
	var value uint32
	ok, _, err := kernel.NewProc("ReadProcessMemory").Call(^uintptr(0), address, uintptr(unsafe.Pointer(&value)), 4, 0)
	if ok == 0 {
		return 0, err
	}
	return value, nil
}

func checkLoopback(base uintptr) error {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer listener.Close()
	socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, syscall.IPPROTO_TCP)
	if err != nil {
		return err
	}
	defer syscall.Closesocket(socket)
	addr := [16]byte{syscall.AF_INET}
	binary.BigEndian.PutUint16(addr[2:4], uint16(listener.Addr().(*net.TCPAddr).Port))
	copy(addr[4:8], []byte{127, 0, 0, 1})
	ok, _, last := syscall.SyscallN(base+loopbackSite-12, uintptr(socket), uintptr(unsafe.Pointer(&addr[0])), uintptr(len(addr)))
	if ok != 0 {
		return fmt.Errorf("loopback connect failed: %v", last)
	}
	if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	peer, err := listener.AcceptTCP()
	if err != nil {
		return err
	}
	peer.Close()
	fmt.Println("PASS loopback connects to a real local listener")
	return nil
}
