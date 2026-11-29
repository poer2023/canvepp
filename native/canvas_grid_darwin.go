package main

/*
#cgo LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>

// Use the same rounded-rect rasterization as the NSGo canvas on macOS.
static void canvasGridMask(unsigned char *pixels, int size, int count, double pitch,
                           double dot, double x0, double y0) {
	CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
	CGContextRef ctx = CGBitmapContextCreate(pixels, size, size, 8, size * 4, space,
	                                       kCGBitmapByteOrder32Big | kCGImageAlphaPremultipliedLast);
	CGColorSpaceRelease(space);
	if (!ctx) return;
	CGContextSetRGBFillColor(ctx, 1, 1, 1, 1);
	CGContextTranslateCTM(ctx, 0, size);
	CGContextScaleCTM(ctx, 1, -1);
	for (int y = 0; y < count; y++) {
		for (int x = 0; x < count; x++) {
			CGRect rect = CGRectMake(x0 + x*pitch, y0 + y*pitch, dot, dot);
			CGPathRef path = CGPathCreateWithRoundedRect(rect, dot/2, dot/2, NULL);
			CGContextAddPath(ctx, path);
			CGPathRelease(path);
		}
	}
	CGContextFillPath(ctx);
	CGContextRelease(ctx);
}
*/
import "C"

import (
	"image"
	"unsafe"

	ui "canvepp/native/internal/nsview"
)

func rasterCanvasGrid(bitmap *image.RGBA, count int, pitch, dot, x, y float32, ink, paper ui.Color) {
	C.canvasGridMask((*C.uchar)(unsafe.Pointer(&bitmap.Pix[0])), C.int(bitmap.Rect.Dx()), C.int(count),
		C.double(pitch), C.double(dot), C.double(x), C.double(y))
	if paper.A == 0 {
		for i := 0; i < len(bitmap.Pix); i += 4 {
			alpha := int(bitmap.Pix[i+3]) * int(ink.A) / 255
			bitmap.Pix[i+0] = uint8(int(ink.R) * alpha / 255)
			bitmap.Pix[i+1] = uint8(int(ink.G) * alpha / 255)
			bitmap.Pix[i+2] = uint8(int(ink.B) * alpha / 255)
			bitmap.Pix[i+3] = uint8(alpha)
		}
		return
	}
	r, g, b := int(paper.R), int(paper.G), int(paper.B)
	dr, dg, db := int(ink.R)-r, int(ink.G)-g, int(ink.B)-b
	// The native paths are composited over the opaque canvas by a separate
	// layer. Blend their coverage towards the border color once to keep the
	// edge rounding, including the direction of rounding on a light surface.
	for i := 0; i < len(bitmap.Pix); i += 4 {
		coverage := int(bitmap.Pix[i+3]) * int(ink.A)
		bitmap.Pix[i+0] = uint8(r + dr*coverage/(255*255))
		bitmap.Pix[i+1] = uint8(g + dg*coverage/(255*255))
		bitmap.Pix[i+2] = uint8(b + db*coverage/(255*255))
		bitmap.Pix[i+3] = 255
	}
}
