//go:build cgo

package noteview

/*
#cgo LDFLAGS: -framework CoreFoundation -framework CoreText -framework CoreGraphics
#include <CoreFoundation/CoreFoundation.h>
#include <CoreText/CoreText.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

static int noteTaskInk(const char *text, size_t length, const char *family, double size,
	int weight, int italic, double *top, double *bottom) {
	CTFontRef font = NULL;
	if (!family || !*family) {
		font = CTFontCreateUIFontForLanguage(kCTFontUIFontSystem, size, NULL);
	} else if (strcmp(family, "monospace") == 0) {
		font = CTFontCreateUIFontForLanguage(kCTFontUIFontUserFixedPitch, size, NULL);
	} else {
		CFStringRef name = CFStringCreateWithCString(NULL, family, kCFStringEncodingUTF8);
		if (!name) return 0;
		font = CTFontCreateWithName(name, size, NULL);
		if (!font) {
			CFRelease(name);
			return 0;
		}
		CFStringRef foundFamily = CTFontCopyFamilyName(font);
		CFStringRef foundName = CTFontCopyPostScriptName(font);
		int exists = CFEqual(name, foundFamily) || CFEqual(name, foundName);
		CFRelease(foundName);
		CFRelease(foundFamily);
		CFRelease(name);
		if (!exists) {
			CFRelease(font);
			return 0;
		}
	}
	if (!font) return 0;
	CTFontSymbolicTraits traits = (weight >= 700 ? kCTFontBoldTrait : 0) | (italic ? kCTFontItalicTrait : 0);
	if (traits) {
		CTFontRef styled = CTFontCreateCopyWithSymbolicTraits(font, size, NULL, traits, traits);
		if (styled) {
			CFRelease(font);
			font = styled;
		}
	}
	CFStringRef str = CFStringCreateWithBytes(NULL, (const UInt8 *)text, length, kCFStringEncodingUTF8, false);
	if (!str) {
		CFRelease(font);
		return 0;
	}
	const void *key = kCTFontAttributeName;
	const void *value = font;
	CFDictionaryRef attrs = CFDictionaryCreate(NULL, &key, &value, 1, &kCFTypeDictionaryKeyCallBacks,
		&kCFTypeDictionaryValueCallBacks);
	CFAttributedStringRef attributed = CFAttributedStringCreate(NULL, str, attrs);
	CTLineRef line = CTLineCreateWithAttributedString(attributed);
	CGFloat ascent = 0;
	CTLineGetTypographicBounds(line, &ascent, NULL, NULL);
	ascent = fmax(ascent, CTFontGetAscent(font));
	CGRect ink = CTLineGetBoundsWithOptions(line, kCTLineBoundsUseGlyphPathBounds);
	if (CGRectIsEmpty(ink)) {
		ink = CTLineGetImageBounds(line, NULL);
	}
	*top = ascent - CGRectGetMaxY(ink);
	*bottom = ascent - CGRectGetMinY(ink);
	CFRelease(line);
	CFRelease(attributed);
	CFRelease(attrs);
	CFRelease(str);
	CFRelease(font);
	return !CGRectIsEmpty(ink);
}
*/
import "C"

import (
	"unsafe"

	ui "canvepp/native/internal/nsview"
)

func taskInkBounds(text string, font ui.Font) (float32, float32, bool) {
	var family *C.char
	if font.Family != "" {
		family = C.CString(font.Family)
		defer C.free(unsafe.Pointer(family))
	}
	var italic C.int
	if font.Italic {
		italic = 1
	}
	var top, bottom C.double
	ok := C.noteTaskInk((*C.char)(unsafe.Pointer(unsafe.StringData(text))), C.size_t(len(text)),
		family, C.double(font.Size), C.int(font.Weight), italic, &top, &bottom)
	return float32(top), float32(bottom), ok != 0
}
