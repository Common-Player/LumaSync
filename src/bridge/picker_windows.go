package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

func prepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// IFileOpenDialog and IShellItem, in Windows SDK ShObjIdl_core.h vtable order.
// The bridge has no dependencies beyond Go and the built-in Windows APIs.
type openDialog struct {
	vt *struct {
		_                      [2]uintptr
		release, show          uintptr
		_                      [5]uintptr
		setOptions, getOptions uintptr
		_                      [6]uintptr
		setTitle               uintptr
		_                      [2]uintptr
		getResult              uintptr
	}
}
type shellItem struct {
	vt *struct {
		_              [2]uintptr
		release        uintptr
		_              [2]uintptr
		getDisplayName uintptr
	}
}

var pickerLock sync.Mutex

func pick() (any, error) {
	if !pickerLock.TryLock() {
		return nil, errors.New("请先完成已打开的文件夹选择")
	}
	defer pickerLock.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	failed := errors.New("无法打开系统选择器，请输入目录的完整路径")
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	ole := syscall.NewLazyDLL(filepath.Join(system, "ole32.dll"))
	user := syscall.NewLazyDLL(filepath.Join(system, "user32.dll"))
	kernel := syscall.NewLazyDLL(filepath.Join(system, "kernel32.dll"))

	// COM STA, with legacy OLE1 DDE disabled. S_FALSE also needs balancing.
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2|4)
	if int32(hr) < 0 {
		return nil, failed
	}
	defer ole.NewProc("CoUninitialize").Call()
	class := syscall.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iid := syscall.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	var dialog *openDialog
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&dialog)))
	if int32(hr) < 0 || dialog == nil {
		return nil, failed
	}
	self := uintptr(unsafe.Pointer(dialog))
	defer syscall.SyscallN(dialog.vt.release, self)

	const (
		noChangeDir     = 0x8
		pickFolders     = 0x20
		forceFileSystem = 0x40
		pathMustExist   = 0x800
		dontAddToRecent = 0x02000000
		cancelled       = 0x800704c7
		fileSystemPath  = 0x80058000
	)
	var flags uint32
	hr, _, _ = syscall.SyscallN(dialog.vt.getOptions, self, uintptr(unsafe.Pointer(&flags)))
	if int32(hr) < 0 {
		return nil, failed
	}
	flags |= noChangeDir | pickFolders | forceFileSystem | pathMustExist | dontAddToRecent
	hr, _, _ = syscall.SyscallN(dialog.vt.setOptions, self, uintptr(flags))
	if int32(hr) < 0 {
		return nil, failed
	}
	title, _ := syscall.UTF16PtrFromString("选择同步文件夹 · 轻同步")
	syscall.SyscallN(dialog.vt.setTitle, self, uintptr(unsafe.Pointer(title)))
	name, _ := syscall.UTF16PtrFromString("LumaSync.Desktop.v1")
	owner, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(name)), 0)
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(owner); visible == 0 {
		owner = 0
	}

	hr, _, _ = syscall.SyscallN(dialog.vt.show, self, owner)
	if uint32(hr) == cancelled {
		return Obj{"path": ""}, nil
	}
	if int32(hr) < 0 {
		return nil, failed
	}
	var item *shellItem
	hr, _, _ = syscall.SyscallN(dialog.vt.getResult, self, uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return nil, failed
	}
	defer syscall.SyscallN(item.vt.release, uintptr(unsafe.Pointer(item)))
	var path *uint16
	hr, _, _ = syscall.SyscallN(item.vt.getDisplayName, uintptr(unsafe.Pointer(item)), fileSystemPath, uintptr(unsafe.Pointer(&path)))
	if int32(hr) < 0 || path == nil {
		return nil, failed
	}
	defer ole.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(path)))
	length, _, _ := kernel.NewProc("lstrlenW").Call(uintptr(unsafe.Pointer(path)))
	if length == 0 || length > 32767 {
		return nil, failed
	}
	return Obj{"path": syscall.UTF16ToString(unsafe.Slice(path, int(length)))}, nil
}

func openDir(path string) error {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), path)
	if e := c.Start(); e != nil {
		return e
	}
	go c.Wait()
	return nil
}
