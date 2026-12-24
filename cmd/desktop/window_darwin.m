#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Security/Security.h>
#import "_cgo_export.h"

char *uiLanguage(void) {
    @autoreleasepool { return strdup(NSLocale.preferredLanguages.firstObject.UTF8String ?: "en"); }
}

static NSString *RVLabel(NSString *key) {
    char *s = routeLabel((char *)key.UTF8String);
    NSString *label = [NSString stringWithUTF8String:s];
    free(s);
    return label;
}

static NSMutableDictionary *item(const char *ident) {
    return [NSMutableDictionary dictionaryWithDictionary:@{
        (id)kSecClass:(id)kSecClassGenericPassword,
        (id)kSecAttrService:@"local.routevpn.profile",
        (id)kSecAttrAccount:[NSString stringWithUTF8String:ident]
    }];
}
int secretPut(const char *ident,const char *raw) {
    @autoreleasepool {
        NSMutableDictionary *q=item(ident);
        q[(id)kSecAttrLabel]=@"RouteVPN";
        q[(id)kSecValueData]=[NSData dataWithBytes:raw length:strlen(raw)];
        return SecItemAdd((CFDictionaryRef)q,NULL);
    }
}
char *secretGet(const char *ident) {
    @autoreleasepool {
        NSMutableDictionary *q=item(ident);
        q[(id)kSecReturnData]=@YES;
        CFTypeRef ref=NULL;
        if (SecItemCopyMatching((CFDictionaryRef)q,&ref)!=errSecSuccess) return NULL;
        NSData *data=(NSData *)ref;
        char *val=strndup(data.bytes,data.length);
        CFRelease(ref);
        return val;
    }
}
int secretRemove(const char *ident) {
    @autoreleasepool {
        OSStatus err=SecItemDelete((CFDictionaryRef)item(ident));
        return err==errSecItemNotFound ? 0 : err;
    }
}
void alertUser(const char *message) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        NSAlert *alert=[NSAlert new];
        alert.messageText=@"RouteVPN";
        alert.informativeText=[NSString stringWithUTF8String:message];
        [alert runModal];
        [alert release];
    }
}

@interface WindowDelegate : NSObject <NSApplicationDelegate, WKScriptMessageHandlerWithReply, WKNavigationDelegate, WKUIDelegate>
@property(nonatomic,retain) NSWindow *window;
@property(nonatomic,retain) NSStatusItem *tray;
@property(nonatomic,retain) WKWebView *view;
@end

@implementation WindowDelegate
- (void)installService:(id)sender { manageService(0); }
- (void)uninstallService:(id)sender { manageService(1); }
- (void)showWindow:(id)sender {
    [NSApp activateIgnoringOtherApps:YES];
    [self.window makeKeyAndOrderFront:nil];
}
- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
    [self showWindow:nil];
    return YES;
}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    [NSApp stop:nil];
    [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:YES];
    return NSTerminateCancel;
}
- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message replyHandler:(void (^)(id,NSString *))reply {
    if (!message.frameInfo.isMainFrame || ![message.body isKindOfClass:NSString.class]) {
        reply(nil,@"Invalid request");return;
    }
    char *result=routeDispatch((char *)[message.body UTF8String]);
    NSString *answer=[NSString stringWithUTF8String:result];
    free(result);
    NSString *status=[NSJSONSerialization JSONObjectWithData:[answer dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil][@"State"][@"Status"];
    BOOL online=[status isEqualToString:@"online"];
    self.tray.button.image=[NSImage imageWithSystemSymbolName:online ? @"lock.shield.fill" : @"shield" accessibilityDescription:@"RouteVPN"];
    self.tray.button.toolTip=online ? RVLabel(@"RouteVPN • Подключено") : @"RouteVPN";
    reply(answer,nil);
}
- (void)webView:(WKWebView *)view decidePolicyForNavigationAction:(WKNavigationAction *)action decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    BOOL local=[action.request.URL.absoluteString isEqualToString:@"about:blank"];
    decide(local ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView *)view runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))complete {
    NSOpenPanel *panel=[NSOpenPanel openPanel];
    panel.allowsMultipleSelection=NO;
    panel.canChooseDirectories=NO;
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse r){complete(r==NSModalResponseOK ? panel.URLs : nil);}];
}
@end

void windowRun(const char *html) {
    @autoreleasepool {
        NSApplication *app=[NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];
        WindowDelegate *delegate=[WindowDelegate new];app.delegate=delegate;
        NSMenu *menu=[NSMenu new];app.mainMenu=menu;
        NSMenu *main=[[NSMenu alloc] initWithTitle:@"RouteVPN"];
        [menu addItemWithTitle:@"RouteVPN" action:nil keyEquivalent:@""].submenu=main;
        [main addItemWithTitle:RVLabel(@"Настроить сетевой модуль…") action:@selector(installService:) keyEquivalent:@""].target=delegate;
        [main addItemWithTitle:RVLabel(@"Удалить сетевой модуль…") action:@selector(uninstallService:) keyEquivalent:@""].target=delegate;
        [main addItem:[NSMenuItem separatorItem]];
        [main addItemWithTitle:RVLabel(@"Скрыть RouteVPN") action:@selector(hide:) keyEquivalent:@"h"];
        [main addItemWithTitle:RVLabel(@"Завершить RouteVPN") action:@selector(terminate:) keyEquivalent:@"q"];
        NSMenu *edit=[[NSMenu alloc] initWithTitle:RVLabel(@"Правка")];
        [menu addItemWithTitle:RVLabel(@"Правка") action:nil keyEquivalent:@""].submenu=edit;
        [edit addItemWithTitle:RVLabel(@"Отменить действие") action:@selector(undo:) keyEquivalent:@"z"];
        [edit addItemWithTitle:RVLabel(@"Вырезать") action:@selector(cut:) keyEquivalent:@"x"];
        [edit addItemWithTitle:RVLabel(@"Копировать") action:@selector(copy:) keyEquivalent:@"c"];
        [edit addItemWithTitle:RVLabel(@"Вставить") action:@selector(paste:) keyEquivalent:@"v"];
        [edit addItemWithTitle:RVLabel(@"Выделить всё") action:@selector(selectAll:) keyEquivalent:@"a"];
        [edit addItemWithTitle:RVLabel(@"Выбрать всё") action:@selector(selectAll:) keyEquivalent:@"a"];
        NSMenu *wnd=[[NSMenu alloc] initWithTitle:RVLabel(@"Окно")];
        [menu addItemWithTitle:RVLabel(@"Окно") action:nil keyEquivalent:@""].submenu=wnd;
        [wnd addItemWithTitle:RVLabel(@"Свернуть") action:@selector(performMiniaturize:) keyEquivalent:@"m"];
        [wnd addItemWithTitle:RVLabel(@"Закрыть") action:@selector(performClose:) keyEquivalent:@"w"];
        [wnd addItemWithTitle:RVLabel(@"Показать RouteVPN") action:@selector(showWindow:) keyEquivalent:@"1"].target=delegate;
        delegate.tray=[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
        delegate.tray.button.image=[NSImage imageWithSystemSymbolName:@"shield" accessibilityDescription:@"RouteVPN"];
        NSMenu *tray=[NSMenu new];
        [tray addItemWithTitle:RVLabel(@"Показать RouteVPN") action:@selector(showWindow:) keyEquivalent:@""].target=delegate;
        [tray addItemWithTitle:RVLabel(@"Завершить RouteVPN") action:@selector(terminate:) keyEquivalent:@""];
        delegate.tray.menu=tray;
        NSRect size=NSMakeRect(0,0,516,660);
        NSWindow *win=[[NSWindow alloc] initWithContentRect:size styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskMiniaturizable|NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:NO];
        win.title=@"RouteVPN";win.releasedWhenClosed=NO;
        win.contentMinSize=NSMakeSize(434,510);
        win.contentMaxSize=NSMakeSize(740,1300);
        win.titlebarAppearsTransparent=YES;
        win.titleVisibility=NSWindowTitleHidden;
        win.backgroundColor=[NSColor colorWithSRGBRed:0.96 green:0.97 blue:0.98 alpha:1];
        [win center];
        delegate.window=win;
        WKWebViewConfiguration *config=[WKWebViewConfiguration new];
        config.websiteDataStore=WKWebsiteDataStore.nonPersistentDataStore;
        [config.userContentController addScriptMessageHandlerWithReply:delegate contentWorld:WKContentWorld.pageWorld name:@"app"];
        WKWebView *view=[[WKWebView alloc] initWithFrame:size configuration:config];
        view.navigationDelegate=delegate;view.UIDelegate=delegate;
        delegate.view=view;win.contentView=view;
        [view loadHTMLString:[NSString stringWithUTF8String:html] baseURL:nil];
        [delegate showWindow:nil];
        [app run];
    }
}

#import <ServiceManagement/ServiceManagement.h>
int loginService(int action) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            SMAppService *service=SMAppService.mainAppService;
            NSError *error=nil;
            if (action==1 && service.status!=SMAppServiceStatusEnabled) {
                [service registerAndReturnError:&error];
            } else if (action==0 && service.status!=SMAppServiceStatusNotRegistered) {
                [service unregisterAndReturnError:&error];
            }
            if (service.status==SMAppServiceStatusRequiresApproval) return 2;
            if (error) return -1;
            return service.status==SMAppServiceStatusEnabled ? 1 : 0;
        }
        return -2; // Monterey uses a per-user LaunchAgent.
    }
}
