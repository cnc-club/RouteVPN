#import <Foundation/Foundation.h>
#import <SystemConfiguration/SystemConfiguration.h>

// A fresh key belongs to this session only. configd removes it even if the
// worker is killed. The DNS settings of existing network services stay intact.
SCDynamicStoreRef addResolver(const char *server, const char *domains) {
    @autoreleasepool {
        SCDynamicStoreRef store = SCDynamicStoreCreate(NULL, CFSTR("RouteVPN"), NULL, NULL);
        if (!store) return NULL;
        NSString *key = [NSString stringWithFormat:@"State:/Network/Service/RouteVPN-%@/DNS",
                         [NSUUID UUID].UUIDString];
        NSDictionary *settings = @{
            (NSString *)kSCPropNetDNSServerAddresses: @[[NSString stringWithUTF8String:server]],
            (NSString *)kSCPropNetDNSSupplementalMatchDomains:
                [[NSString stringWithUTF8String:domains] componentsSeparatedByString:@"\n"],
            // Never expand short names such as "printer" with a bypass suffix.
            @"SupplementalMatchDomainsNoSearch": @1
        };
        if (!SCDynamicStoreAddTemporaryValue(store, (CFStringRef)key, (CFDictionaryRef)settings)) {
            CFRelease(store);
            return NULL;
        }
        return store;
    }
}
