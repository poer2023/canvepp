//go:build cgo

package main

/*
#cgo LDFLAGS: -framework CoreFoundation -framework CoreGraphics -framework ImageIO
#include <CoreFoundation/CoreFoundation.h>
#include <CoreGraphics/CoreGraphics.h>
#include <ImageIO/ImageIO.h>

static int noteThumbnailRGBA(const void *data, size_t len, int tier, void *pixels, int w, int h) {
	CFDataRef encoded = CFDataCreateWithBytesNoCopy(NULL, data, len, kCFAllocatorNull);
	if (!encoded) return 0;
	CGImageSourceRef source = CGImageSourceCreateWithData(encoded, NULL);
	CFRelease(encoded);
	if (!source) return 0;

	CFNumberRef size = CFNumberCreate(NULL, kCFNumberIntType, &tier);
	const void *keys[] = { kCGImageSourceCreateThumbnailFromImageAlways, kCGImageSourceThumbnailMaxPixelSize };
	const void *values[] = { kCFBooleanTrue, size };
	CFDictionaryRef options = CFDictionaryCreate(NULL, keys, values, 2, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CGImageRef thumbnail = CGImageSourceCreateThumbnailAtIndex(source, 0, options);
	CFRelease(options);
	CFRelease(size);
	CFRelease(source);
	if (!thumbnail) return 0;

	CGColorSpaceRef colors = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
	CGContextRef context = CGBitmapContextCreate(pixels, w, h, 8, w * 4, colors,
		kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
	CGColorSpaceRelease(colors);
	if (context) {
		CGContextDrawImage(context, CGRectMake(0, 0, w, h), thumbnail);
		CGContextRelease(context);
	}
	CGImageRelease(thumbnail);
	return context != NULL;
}
*/
import "C"

import (
	"errors"
	"image"
	"unsafe"
)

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
	if C.noteThumbnailRGBA(unsafe.Pointer(&data[0]), C.size_t(len(data)), C.int(tier), unsafe.Pointer(&dst.Pix[0]), C.int(w), C.int(h)) == 0 {
		return nil, errors.New("无法读取便签缩略图")
	}
	return dst, nil
}
