//go:build darwin && cgo

#include <dns_sd.h>
#include <arpa/inet.h>
#include <errno.h>
#include <poll.h>
#include <stdlib.h>
#include <string.h>

enum { limit = 24 };
typedef struct CVBrowse {
    DNSServiceRef connection;
    int requests, count, error;
    char hosts[limit][kDNSServiceMaxDomainName];
    int ports[limit];
} CVBrowse;

static void resolved(DNSServiceRef ref, DNSServiceFlags flags, uint32_t index,
                     DNSServiceErrorType error, const char *fullname, const char *host,
                     uint16_t port, uint16_t length, const unsigned char *txt, void *context) {
    CVBrowse *b = context;
    if (error || !host || !port || b->count >= limit) return;
    strlcpy(b->hosts[b->count], host, sizeof b->hosts[0]);
    b->ports[b->count++] = ntohs(port);
}

static void found(DNSServiceRef ref, DNSServiceFlags flags, uint32_t index,
                  DNSServiceErrorType error, const char *name, const char *type,
                  const char *domain, void *context) {
    CVBrowse *b = context;
    if (error) { b->error = error; return; }
    if (!(flags & kDNSServiceFlagsAdd) || b->requests >= limit) return;
    DNSServiceRef child = b->connection;
    if (DNSServiceResolve(&child, kDNSServiceFlagsShareConnection, index, name, type,
                          domain, resolved, b) == kDNSServiceErr_NoError) b->requests++;
}

CVBrowse *cvBrowseStart(int *error) {
    CVBrowse *b = calloc(1, sizeof *b);
    if (!b) { *error = kDNSServiceErr_NoMemory; return NULL; }
    *error = DNSServiceCreateConnection(&b->connection);
    if (*error == kDNSServiceErr_NoError) {
        DNSServiceRef child = b->connection;
        *error = DNSServiceBrowse(&child, kDNSServiceFlagsShareConnection, 0,
                                  "_canvepp._tcp", "local.", found, b);
    }
    if (*error != kDNSServiceErr_NoError) {
        if (b->connection) DNSServiceRefDeallocate(b->connection);
        free(b);
        return NULL;
    }
    return b;
}

int cvBrowsePoll(CVBrowse *b, int milliseconds) {
    struct pollfd fd = { DNSServiceRefSockFD(b->connection), POLLIN, 0 };
    int n = poll(&fd, 1, milliseconds);
    if (n < 0) return errno == EINTR ? 0 : errno;
    if (!n) return 0;
    int error = DNSServiceProcessResult(b->connection);
    return error ? error : b->error;
}
int cvBrowseCount(CVBrowse *b) { return b->count; }
const char *cvBrowseHost(CVBrowse *b, int i) { return b->hosts[i]; }
int cvBrowsePort(CVBrowse *b, int i) { return b->ports[i]; }
void cvBrowseClose(CVBrowse *b) {
    DNSServiceRefDeallocate(b->connection); // Releases its browse and resolve operations.
    free(b);
}
