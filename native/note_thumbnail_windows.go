package main

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	noteCreateWIC     = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	noteMemoryStream  = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream")
	noteWICFactory    = windows.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	noteWICFactoryIID = windows.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	noteWICPRGBA      = windows.GUID{Data1: 0x3cc4a650, Data2: 0xa527, Data3: 0x4d37, Data4: [8]byte{0xa9, 0x16, 0x31, 0x42, 0xc7, 0xeb, 0xed, 0xba}}
)

type noteWICObject struct{ vtable *[16]uintptr }

//go:uintptrescapes
func (o *noteWICObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtable[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

func noteThumbnail(data []byte, asset NoteAsset, tier int) (image.Image, error) {
	long := max(asset.Width, asset.Height)
	if long <= tier {
		return decodeAndScaleNoteThumbnail(data, asset, tier)
	}
	if len(data) == 0 {
		return nil, errors.New("便签图片为空")
	}
	w, h := max(1, asset.Width*tier/long), max(1, asset.Height*tier/long)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := copyNoteThumbnailWIC(data, dst); err != nil {
		// WebP is an optional Windows codec. Preserve support for it on
		// machines without the codec using the application's Go decoder.
		if asset.Mime == "image/webp" && errors.Is(err, syscall.Errno(0x88982f50)) { // WINCODEC_ERR_COMPONENTNOTFOUND
			return decodeAndScaleNoteThumbnail(data, asset, tier)
		}
		return nil, fmt.Errorf("无法读取便签缩略图：%w", err)
	}
	return dst, nil
}

func copyNoteThumbnailWIC(data []byte, dst *image.RGBA) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
		return err
	}
	defer windows.CoUninitialize()

	var factory *noteWICObject
	hr, _, _ := noteCreateWIC.Call(uintptr(unsafe.Pointer(&noteWICFactory)), 0, 1,
		uintptr(unsafe.Pointer(&noteWICFactoryIID)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	const release, createDecoderFromStream, createFormatConverter, createScaler = 2, 4, 10, 11
	defer factory.call(release)

	address, _, _ := noteMemoryStream.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	if address == 0 {
		return errors.New("无法读取图片数据")
	}
	// SHCreateMemStream has copied the encoded bytes.
	stream := *(**noteWICObject)(unsafe.Pointer(&address))
	defer stream.call(release)

	var decoder, frame, scaler, converter *noteWICObject
	if err := factory.call(createDecoderFromStream, address, 0, 0, uintptr(unsafe.Pointer(&decoder))); err != nil {
		return err
	}
	defer decoder.call(release)
	const getFrame = 13
	if err := decoder.call(getFrame, 0, uintptr(unsafe.Pointer(&frame))); err != nil {
		return err
	}
	defer frame.call(release)
	if err := factory.call(createScaler, uintptr(unsafe.Pointer(&scaler))); err != nil {
		return err
	}
	defer scaler.call(release)
	const initialize = 8
	if err := scaler.call(initialize, uintptr(unsafe.Pointer(frame)), uintptr(dst.Rect.Dx()), uintptr(dst.Rect.Dy()), 3); err != nil {
		return err
	}
	if err := factory.call(createFormatConverter, uintptr(unsafe.Pointer(&converter))); err != nil {
		return err
	}
	defer converter.call(release)
	if err := converter.call(initialize, uintptr(unsafe.Pointer(scaler)), uintptr(unsafe.Pointer(&noteWICPRGBA)), 0, 0, 0, 0); err != nil {
		return err
	}
	const copyPixels = 7
	return converter.call(copyPixels, 0, uintptr(dst.Stride), uintptr(len(dst.Pix)), uintptr(unsafe.Pointer(&dst.Pix[0])))
}
