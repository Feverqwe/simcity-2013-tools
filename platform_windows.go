package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

func requireClosed() error {
	tasklist := filepath.Join(os.Getenv("SystemRoot"), "System32", "tasklist.exe")
	command := exec.Command(tasklist, "/FI", "IMAGENAME eq SimCity.exe", "/FO", "CSV", "/NH")
	backgroundProcess(command)
	output, err := command.Output()
	if err != nil {
		return fmt.Errorf("check whether SimCity is running: %w", err)
	}
	if bytes.Contains(bytes.ToLower(output), []byte(`"simcity.exe"`)) {
		return fmt.Errorf("close SimCity before changing mods")
	}
	return nil
}

func backgroundProcess(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func publishTextureArchive(source, target string) error {
	from, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to)
}

func lockGame(dataDir string) (func(), error) {
	return lockSetupPath(filepath.Join(dataDir, ".simcity-cleanup.lock"))
}

func lockSetupPath(name string) (func(), error) {
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	const (
		deleteAccess     = 0x00010000
		deleteOnClose    = 0x04000000
		sharingViolation = syscall.Errno(32)
	)
	file, err := syscall.CreateFile(path, deleteAccess|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL|deleteOnClose, 0)
	if err == sharingViolation {
		return nil, fmt.Errorf("another SimCity setup operation is in progress")
	}
	if err != nil {
		return nil, fmt.Errorf("open the SimCity setup lock: %w", err)
	}
	return func() { _ = syscall.CloseHandle(file) }, nil
}

func findGame() string {
	// The EA app registers SimCity in the 32-bit Maxis registry key.
	keyPath, _ := syscall.UTF16PtrFromString(`SOFTWARE\Maxis\SimCity`)
	valueName, _ := syscall.UTF16PtrFromString("Install Dir")
	for _, view := range []uint32{syscall.KEY_WOW64_32KEY, syscall.KEY_WOW64_64KEY} {
		var key syscall.Handle
		if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, keyPath, 0, syscall.KEY_QUERY_VALUE|view, &key); err != nil {
			continue
		}
		var value [32768]uint16
		var kind uint32
		length := uint32(len(value) * 2)
		err := syscall.RegQueryValueEx(key, valueName, nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &length)
		_ = syscall.RegCloseKey(key)
		if err == nil && kind == syscall.REG_SZ && length%2 == 0 {
			path := syscall.UTF16ToString(value[:length/2])
			if filepath.IsAbs(path) {
				data := filepath.Join(path, "SimCityData")
				if info, err := os.Stat(data); err == nil && info.IsDir() {
					return filepath.Clean(path)
				}
			}
		}
	}
	return ""
}
