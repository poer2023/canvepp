//go:build darwin && cgo

#import <AppKit/AppKit.h>
#include <libproc.h>
#include <stdint.h>
#include <unistd.h>

extern void canveppNoteWindowBlur(uintptr_t callback);

uintptr_t canveppObserveNoteWindowBlur(uintptr_t window, uintptr_t callback) {
    id observer = [[NSNotificationCenter defaultCenter]
        addObserverForName:NSWindowDidResignKeyNotification
        object:(NSWindow *)window
        queue:nil
        usingBlock:^(NSNotification *note) { canveppNoteWindowBlur(callback); }];
    return (uintptr_t)[observer retain];
}

void canveppStopObservingNoteWindowBlur(uintptr_t observer) {
    id token = (id)observer;
    [[NSNotificationCenter defaultCenter] removeObserver:token];
    [token release];
}

uint64_t canveppNoteWindowResidentBytes(void) {
    struct proc_taskinfo info;
    if (proc_pidinfo(getpid(), PROC_PIDTASKINFO, 0, &info, sizeof(info)) != sizeof(info)) {
        return 0;
    }
    return info.pti_resident_size;
}
