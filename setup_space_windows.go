package main

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	setupVolumePath = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumePathNameW")
	setupVolumeName = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
	setupDiskFree   = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
)

func lookupSetupVolume(path string) (setupVolume, error) {
	path, err := setupSpaceDirectory(path)
	if err != nil {
		return setupVolume{}, err
	}
	ptr, err := syscall.UTF16PtrFromString(strings.TrimRight(path, `\/`) + `\`)
	if err != nil {
		return setupVolume{}, err
	}
	var free uint64
	if ok, _, err := setupDiskFree.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return setupVolume{}, err
	}
	var root [32768]uint16
	if ok, _, err := setupVolumePath.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&root[0])), uintptr(len(root))); ok == 0 {
		return setupVolume{}, err
	}
	name := syscall.UTF16ToString(root[:])
	id := name
	var guid [64]uint16
	if ok, _, _ := setupVolumeName.Call(uintptr(unsafe.Pointer(&root[0])), uintptr(unsafe.Pointer(&guid[0])), uintptr(len(guid))); ok != 0 {
		id = syscall.UTF16ToString(guid[:])
	}
	return setupVolume{id: strings.ToLower(id), name: name, free: free}, nil
}
