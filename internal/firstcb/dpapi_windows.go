// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package firstcb

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// entropy is the value the first CryptBridge ties its settings to (no
// secret: a guard against accidental reuse).
var entropy = []byte("CryptBridge settings")

// Unprotect opens what Windows protected for the current user (DPAPI). It
// fails for another Windows account. A test puts its own function here.
var Unprotect = func(data []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data))}
	if len(data) > 0 {
		in.Data = &data[0]
	}
	extra := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &extra, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) // ignore: frees the copy of Windows
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
