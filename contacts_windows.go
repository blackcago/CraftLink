package main

import (
	"encoding/json"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"
)

type book struct {
	Me      string
	Friends []contact
}

func protect(b []byte, seal bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, os.ErrInvalid
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var e error
	if seal {
		e = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out)
	} else {
		e = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out)
	}
	runtime.KeepAlive(b)
	if e != nil {
		return nil, e
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
func bookPath() (string, error) {
	dir, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "CraftLink", "friends.dat"), nil
}
func readBook() (book, error) {
	var a book
	file, e := bookPath()
	if e != nil {
		return a, e
	}
	b, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		return a, nil
	}
	if e != nil {
		return a, e
	}
	raw, e := protect(b, false)
	if e != nil {
		return a, e
	}
	e = json.Unmarshal(raw, &a)
	return a, e
}
func (a book) save() error {
	path, e := bookPath()
	if e != nil {
		return e
	}
	raw, e := json.Marshal(a)
	if e != nil {
		return e
	}
	b, e := protect(raw, true)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), "contacts-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ec := f.Close()
	if e != nil {
		return e
	}
	if ec != nil {
		return ec
	}
	return os.Rename(f.Name(), path)
}
