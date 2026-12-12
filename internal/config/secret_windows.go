//go:build windows

package config

import (
	"fmt"
	"syscall"
	"unsafe"
)

// DPAPI: CryptProtectData / CryptUnprotectData из crypt32.dll.
// Токен привязывается к текущему пользователю Windows, поэтому чужой
// человек не прочитает его, даже скопировав config.json.

var (
	crypt32        = syscall.NewLazyDLL("crypt32.dll")
	procProtect    = crypt32.NewProc("CryptProtectData")
	procUnprotect  = crypt32.NewProc("CryptUnprotectData")
	kernel32Secret = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree  = kernel32Secret.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func protectSecret(plain []byte) ([]byte, error) {
	var in dataBlob
	if len(plain) > 0 {
		in.cbData = uint32(len(plain))
		in.pbData = &plain[0]
	}
	var out dataBlob
	r, _, err := procProtect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, // описание не нужно
		0, // дополнительная энтропия не нужна
		0, // зарезервировано
		0, // без окна запроса
		0, // флаги
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return append([]byte(nil), unsafe.Slice(out.pbData, out.cbData)...), nil
}

func unprotectSecret(enc []byte) ([]byte, error) {
	var in dataBlob
	if len(enc) > 0 {
		in.cbData = uint32(len(enc))
		in.pbData = &enc[0]
	}
	var out dataBlob
	r, _, err := procUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return append([]byte(nil), unsafe.Slice(out.pbData, out.cbData)...), nil
}
