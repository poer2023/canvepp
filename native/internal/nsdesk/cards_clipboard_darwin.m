//go:build darwin && cgo

#import <AppKit/AppKit.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static NSPasteboardType const graphType = @"application/vnd.canvepp.cards+json";

uint64_t canveppClipboardWrite(const char *text, int tlen, const void *graph, int glen,
                             const void *png, int plen, uint64_t previous) {
    @autoreleasepool {
        NSPasteboard *board = NSPasteboard.generalPasteboard;
        if (previous && previous != (uint64_t)board.changeCount) return 0;
        NSPasteboardItem *item = [[[NSPasteboardItem alloc] init] autorelease];
        NSString *string = [[[NSString alloc] initWithBytes:text ?: "" length:tlen
            encoding:NSUTF8StringEncoding] autorelease];
        if (string) [item setString:string forType:NSPasteboardTypeString];
        if (glen > 0) [item setData:[NSData dataWithBytes:graph length:glen] forType:graphType];
        if (plen > 0) [item setData:[NSData dataWithBytes:png length:plen] forType:NSPasteboardTypePNG];
        [board clearContents];
        return [board writeObjects:@[item]] ? (uint64_t)board.changeCount : 0;
    }
}

void *canveppClipboardRead(int *size) {
    @autoreleasepool {
        NSData *data = [NSPasteboard.generalPasteboard dataForType:graphType];
        if (data.length == 0 || data.length >= 4 * 1024 * 1024) return NULL;
        void *result = malloc(data.length);
        if (result) {
            memcpy(result, data.bytes, data.length);
            *size = (int)data.length;
        }
        return result;
    }
}
