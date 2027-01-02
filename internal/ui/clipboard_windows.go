package ui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"github.com/9theresa9/ChatCli/internal/transfer"
	"golang.org/x/sys/windows"
)

func writeClipboard(text string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return errClipboard
	}
	wide, err := windows.UTF16FromString(text)
	if err != nil {
		return errClipboard
	}
	defer clear(wide)
	var buf bytes.Buffer
	buf.Write([]byte{0xff, 0xfe}) // Signal UTF-16LE even for short non-ASCII selections.
	if binary.Write(&buf, binary.LittleEndian, wide[:len(wide)-1]) != nil {
		return errClipboard
	}
	defer clear(buf.Bytes())
	_, err = runClipboard(filepath.Join(dir, "clip.exe"), nil, []string{"SystemRoot=" + filepath.Dir(dir)}, buf.Bytes())
	return err
}

// A clipboard owner may delay rendering. Never let repeated commands pile up
// blocked OS threads. The result channel also drains safely after a timeout.
var readingClipboard = make(chan struct{}, 1)

func clipboardImage() ([]byte, error) {
	select {
	case readingClipboard <- struct{}{}:
	default:
		return nil, errClipboard
	}
	ch := make(chan []byte, 1)
	go func() {
		defer func() { <-readingClipboard }()
		ch <- windowsImage()
	}()
	select {
	case data := <-ch:
		if len(data) > 0 {
			return data, nil
		}
	case <-time.After(2 * time.Second):
	}
	return nil, errClipboard
}

func windowsImage() []byte {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user := windows.NewLazySystemDLL("user32.dll")
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	if ok, _, _ := user.NewProc("OpenClipboard").Call(0); ok == 0 {
		return nil
	}
	defer user.NewProc("CloseClipboard").Call()
	// Prefer the registered PNG format. A desktop screenshot may expose
	// only an uncompressed, bottom-up CF_DIB bitmap.
	name, _ := windows.UTF16PtrFromString("PNG")
	id, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(name)))
	handle, _, _ := user.NewProc("GetClipboardData").Call(id)
	dib := handle == 0
	if dib {
		handle, _, _ = user.NewProc("GetClipboardData").Call(8)
	}
	if handle == 0 {
		return nil
	}
	size, _, _ := kernel.NewProc("GlobalSize").Call(handle)
	if size == 0 || size > 32<<20 || (!dib && size > transfer.Limit) {
		return nil
	}
	addr, _, _ := kernel.NewProc("GlobalLock").Call(handle)
	if addr == 0 {
		return nil
	}
	defer kernel.NewProc("GlobalUnlock").Call(handle)
	raw := make([]byte, int(size))
	kernel.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&raw[0])), addr, size)
	if !dib {
		return raw
	}
	defer clear(raw)
	return bitmapPNG(raw)
}

func bitmapPNG(b []byte) []byte {
	if len(b) < 40 {
		return nil
	}
	u32 := binary.LittleEndian.Uint32
	u16 := binary.LittleEndian.Uint16
	head, w, h := int(u32(b)), int(int32(u32(b[4:]))), int(int32(u32(b[8:])))
	bits := u16(b[14:])
	if head < 40 || head > len(b) || u16(b[12:]) != 1 || bits != 24 && bits != 32 || u32(b[16:]) != 0 || u32(b[32:]) != 0 {
		return nil
	}
	top := h < 0
	if top {
		h = -h
	}
	if w < 1 || h < 1 || w > 8192 || h > 8192 || w*h > 8000000 {
		return nil
	}
	step := int(bits / 8)
	stride := (w*step + 3) &^ 3
	if stride*h > len(b)-head {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := h - 1 - y
		if top {
			row = y
		}
		p := b[head+stride*row:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			dst[0], dst[1], dst[2], dst[3] = p[2], p[1], p[0], 255
			p, dst = p[step:], dst[4:]
		}
	}
	var out imageBuffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.data.Bytes()
}
