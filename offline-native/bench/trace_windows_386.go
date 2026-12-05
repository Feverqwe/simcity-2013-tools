package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func checkTrace(library string) error {
	dll, err := syscall.LoadDLL(library)
	if err != nil {
		return err
	}
	defer dll.Release()
	start, err := dll.FindProc("_SimCityTraceStart@20")
	if err != nil {
		return err
	}
	stop, err := dll.FindProc("_SimCityTraceStop@0")
	if err != nil {
		return err
	}
	selected, err := listenLocal()
	if err != nil {
		return err
	}
	defer selected.Close()
	other, err := listenLocal()
	if err != nil {
		return err
	}
	defer other.Close()

	ws := syscall.NewLazyDLL("ws2_32.dll")
	imports := []*syscall.LazyProc{
		ws.NewProc("send"), ws.NewProc("recv"), ws.NewProc("getpeername"),
		ws.NewProc("WSAGetLastError"), ws.NewProc("WSASetLastError"),
		kernel.NewProc("CreateFileW"), kernel.NewProc("WriteFile"), kernel.NewProc("CloseHandle"),
		kernel.NewProc("GetTickCount"), kernel.NewProc("Sleep"), kernel.NewProc("VirtualProtect"),
	}
	api := make([]uintptr, len(imports))
	for i, entry := range imports {
		if err := entry.Find(); err != nil {
			return err
		}
		api[i] = entry.Addr()
	}
	defer runtime.KeepAlive(api)
	slots := [2]uintptr{api[0], api[1]}
	dir, err := os.MkdirTemp("", "simcity-socket-trace-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	traceFile := filepath.Join(dir, "loopback.bin")
	path, err := syscall.UTF16PtrFromString(traceFile)
	if err != nil {
		return err
	}
	port := uintptr(selected.Addr().(*net.TCPAddr).Port)
	result, _, _ := start.Call(uintptr(unsafe.Pointer(&api[0])), uintptr(unsafe.Pointer(path)), port,
		uintptr(unsafe.Pointer(&slots[0])), uintptr(unsafe.Pointer(&slots[1])))
	if result != 1 {
		return fmt.Errorf("install trace hooks returned %d", result)
	}
	stopped := false
	defer func() {
		if !stopped {
			stop.Call()
		}
	}()

	request := []byte{0, 'r', 'e', 'q', 255}
	response := []byte{0, 'r', 'e', 'p', 254}
	if err := exchangeTraceBytes(selected, slots, request, response); err != nil {
		return err
	}
	if err := exchangeTraceBytes(other, slots, []byte("include me only on the wrong port"), []byte("ignored")); err != nil {
		return err
	}
	var one byte
	count, _, last := syscall.SyscallN(slots[0], ^uintptr(0), uintptr(unsafe.Pointer(&one)), 1, 0)
	if int32(count) != -1 || last != syscall.Errno(10038) {
		return fmt.Errorf("hook changed the invalid-socket result or Winsock error: %#x, %v", count, last)
	}

	result, _, _ = stop.Call()
	stopped = result == 0
	if !stopped || slots != [2]uintptr{api[0], api[1]} {
		return fmt.Errorf("trace stop=%d or original imports were not restored", result)
	}
	recorded, err := os.ReadFile(traceFile)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(recorded, []byte("SC13SOCK")) {
		return fmt.Errorf("trace has no header")
	}
	recorded = recorded[8:]
	for i, want := range [][]byte{request, response} {
		if len(recorded) < 16 {
			return fmt.Errorf("missing trace record %d", i)
		}
		direction := binary.LittleEndian.Uint32(recorded[8:12])
		length := binary.LittleEndian.Uint32(recorded[12:16])
		recorded = recorded[16:]
		if direction != uint32(i+1) || length != uint32(len(want)) || len(recorded) < int(length) || !bytes.Equal(recorded[:length], want) {
			return fmt.Errorf("native trace changed a record's direction, length, or payload")
		}
		recorded = recorded[length:]
	}
	if len(recorded) != 0 {
		return fmt.Errorf("trace included an unselected socket")
	}
	fmt.Println("PASS patched Winsock slots record both directions unchanged and exclude a second local port")
	fmt.Println("PASS failed sends preserve Winsock errors and trace stop restores original imports")
	return nil
}

func listenLocal() (*net.TCPListener, error) {
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
}

func exchangeTraceBytes(listener *net.TCPListener, slots [2]uintptr, request, response []byte) error {
	socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, syscall.IPPROTO_TCP)
	if err != nil {
		return err
	}
	defer syscall.Closesocket(socket)
	addr := &syscall.SockaddrInet4{Port: listener.Addr().(*net.TCPAddr).Port, Addr: [4]byte{127, 0, 0, 1}}
	if err := syscall.Connect(socket, addr); err != nil {
		return err
	}
	if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	peer, err := listener.AcceptTCP()
	if err != nil {
		return err
	}
	defer peer.Close()
	if err := peer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	sent, _, _ := syscall.SyscallN(slots[0], uintptr(socket), uintptr(unsafe.Pointer(&request[0])), uintptr(len(request)), 0)
	if sent != uintptr(len(request)) {
		return fmt.Errorf("unexpected send byte count %d", sent)
	}
	got := make([]byte, len(request))
	if _, err := io.ReadFull(peer, got); err != nil || !bytes.Equal(got, request) {
		return fmt.Errorf("trace changed bytes received by peer: %v", err)
	}
	if _, err := peer.Write(response); err != nil {
		return err
	}
	got = make([]byte, len(response))
	read, _, _ := syscall.SyscallN(slots[1], uintptr(socket), uintptr(unsafe.Pointer(&got[0])), uintptr(len(got)), 0)
	if read != uintptr(len(got)) || !bytes.Equal(got, response) {
		return fmt.Errorf("trace changed bytes returned to client")
	}
	return nil
}
