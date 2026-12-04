package main

import (
	"syscall"
	"unsafe"

	"bandscribe/internal/i18n"
)

// tr is key's text in the shell's language; args are name/value pairs.
// Words live in internal/i18n/locales/<lang>/desktop.json (and common.json).
func tr(key string, args ...any) string { return i18n.T(uiLang(), key, args...) }

// uiLang is 設定's language, or the Windows display language when it follows the system.
func uiLang() string {
	if lang := i18n.Normalize(prefs.Language); lang != "" {
		return lang
	}
	return systemLang
}

var systemLang = func() string {
	buffer := make([]uint16, 85)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
	if id, _, _ := proc.Call(); id != 0 {
		// The primary language ID of LANG_CHINESE is 0x04.
		if id&0x3ff == 0x04 {
			return i18n.Chinese
		}
		return i18n.English
	}
	name := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	if n, _, _ := name.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer))); n > 0 {
		if lang := i18n.Normalize(syscall.UTF16ToString(buffer)); lang != "" {
			return lang
		}
	}
	return i18n.Chinese
}()

// trWrap is err with key's text as its message; the text gets err as {error}.
func trWrap(err error, key string, args ...any) error {
	return &trError{tr(key, append(args, "error", err.Error())...), err}
}

type trError struct {
	message string
	err     error
}

func (e *trError) Error() string { return e.message }
func (e *trError) Unwrap() error { return e.err }

// trMap is the text of id's key in keys, or "" when id has none.
func trMap(keys map[string]string, id string) string {
	if key, ok := keys[id]; ok {
		return tr(key)
	}
	return ""
}
