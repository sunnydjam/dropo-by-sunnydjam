#import <DropoAppleCore/DropoAppleCore.h>
#import <Network/Network.h>
#import <NetworkExtension/NetworkExtension.h>
#import <TargetConditionals.h>
#import <net/if.h>
#import <netinet/in.h>
#import <os/log.h>

static NSError *TunnelError(NSInteger code, NSString *message) {
    return [NSError errorWithDomain:@"in.droponevedimka.dropo.PacketTunnel"
                               code:code
                           userInfo:@{NSLocalizedDescriptionKey: message}];
}

static NSArray<NEIPv4Route *> *IPv4Routes(id<DropoandroidRoutePrefixIterator> prefixes) {
    NSMutableArray *routes = [NSMutableArray array];
    while ([prefixes hasNext]) {
        DropoandroidRoutePrefix *prefix = [prefixes next];
        [routes addObject:[[NEIPv4Route alloc] initWithDestinationAddress:prefix.address
                                                              subnetMask:prefix.mask]];
    }
    return routes;
}

static NSArray<NEIPv6Route *> *IPv6Routes(id<DropoandroidRoutePrefixIterator> prefixes) {
    NSMutableArray *routes = [NSMutableArray array];
    while ([prefixes hasNext]) {
        DropoandroidRoutePrefix *prefix = [prefixes next];
        [routes addObject:[[NEIPv6Route alloc] initWithDestinationAddress:prefix.address
                                                    networkPrefixLength:@(prefix.prefix)]];
    }
    return routes;
}

@interface DropoPacketTunnelProvider : NEPacketTunnelProvider
    <DropoandroidPlatformInterface, DropoandroidCommandServerHandler>
@property(nonatomic, strong) dispatch_queue_t engineQueue;
@property(nonatomic, strong) DropoandroidCommandServer *engine;
@property(nonatomic, copy) NSString *runtimePath;
@property(atomic, strong) nw_path_monitor_t pathMonitor;
@property(atomic) uint32_t physicalInterfaceIndex;
@end

@implementation DropoPacketTunnelProvider

- (instancetype)init {
    self = [super init];
    if (self) {
        _engineQueue = dispatch_queue_create("in.droponevedimka.dropo.tunnel", DISPATCH_QUEUE_SERIAL);
    }
    return self;
}

- (void)startTunnelWithOptions:(NSDictionary<NSString *, NSObject *> *)options
            completionHandler:(void (^)(NSError *))completionHandler {
    dispatch_async(self.engineQueue, ^{
        NSString *configuration = (NSString *)options[@"configuration"];
        if (![configuration isKindOfClass:NSString.class] || configuration.length == 0) {
            completionHandler(TunnelError(1, @"Откройте DropoVPN и подключитесь из приложения."));
            return;
        }
        if (self.engine) {
            completionHandler(TunnelError(2, @"Туннель DropoVPN уже запущен."));
            return;
        }
        NSBundle *bundle = [NSBundle bundleForClass:self.class];
        NSError *error = nil;
        NSString *prepared = DropoandroidPrepareAppleTunnelConfig(configuration, bundle.resourcePath, &error);
        if (error || prepared.length == 0) {
            completionHandler(TunnelError(3, @"Не удалось подготовить правила VPN."));
            return;
        }
        NSString *pattern = [NSTemporaryDirectory() stringByAppendingPathComponent:@"dropo.XXXXXX"];
        char *storage = strdup(pattern.fileSystemRepresentation);
        if (!storage || !mkdtemp(storage)) {
            free(storage);
            completionHandler(TunnelError(4, @"Не удалось создать каталог сетевого расширения."));
            return;
        }
        self.runtimePath = [NSFileManager.defaultManager stringWithFileSystemRepresentation:storage
                                                                                    length:strlen(storage)];
        free(storage);

        DropoandroidSetupOptions *setup = [DropoandroidSetupOptions new];
        setup.basePath = self.runtimePath;
        setup.workingPath = [self.runtimePath stringByAppendingPathComponent:@"work"];
        setup.tempPath = [self.runtimePath stringByAppendingPathComponent:@"tmp"];
        setup.logMaxLines = 150;
        NSString *version = [bundle objectForInfoDictionaryKey:@"CFBundleShortVersionString"] ?: @"";
        NSData *startup = [DropoandroidEnsureStarted(self.runtimePath, version) dataUsingEncoding:NSUTF8StringEncoding];
        NSDictionary *result = [NSJSONSerialization JSONObjectWithData:startup options:0 error:NULL];

        if ([result[@"success"] boolValue] && DropoandroidSetupAppleTunnel(setup, &error)) {
            self.engine = DropoandroidNewCommandServer(self, self, &error);
            // This process owns the runtime. No TCP or Unix command listener is needed.
            BOOL started = [self.engine startOrReloadService:prepared
                                                    options:[DropoandroidOverrideOptions new]
                                                      error:&error];
            // libbox creates a diagnostic snapshot at start. Keep credentials off disk.
            [NSFileManager.defaultManager removeItemAtPath:
                [self.runtimePath stringByAppendingPathComponent:@"configuration.json"] error:NULL];
            NSString *plan = (NSString *)options[@"sourcePlan"];
            if (started && [plan isKindOfClass:NSString.class] &&
                DropoandroidInstallAppleSourcePlan(prepared, plan) && [self.engine startSourceSelection:&error]) {
                completionHandler(nil);
                return;
            }
        }
        if (error) {
            os_log_error(OS_LOG_DEFAULT, "Dropo VPN startup failed: %{private}@", error);
        }
        [self closeEngine];
        [self setTunnelNetworkSettings:nil completionHandler:^(__unused NSError *cleanupError) {
            completionHandler(TunnelError(5, @"Сетевое расширение не смогло запустить VPN. Проверьте настройки источника."));
        }];
    });
}

- (void)stopTunnelWithReason:(NEProviderStopReason)reason completionHandler:(void (^)(void))completionHandler {
    dispatch_async(self.engineQueue, ^{
        [self closeEngine];
        completionHandler();
    });
}

- (void)handleAppMessage:(NSData *)message completionHandler:(void (^)(NSData *))completionHandler {
    if (!completionHandler) return;
    NSData *request = [@"routes" dataUsingEncoding:NSUTF8StringEncoding];
    completionHandler([message isEqualToData:request] ? [DropoandroidAppleRouteSnapshot() dataUsingEncoding:NSUTF8StringEncoding] : nil);
}

- (void)closeEngine {
    [self.engine stopSourceSelection];
    [self.engine closeService:NULL];
    [self.engine close];
    self.engine = nil;
    [self closeDefaultInterfaceMonitor:nil error:NULL];
    if (self.runtimePath) {
        DropoandroidShutdown();
        [NSFileManager.defaultManager removeItemAtPath:self.runtimePath error:NULL];
        self.runtimePath = nil;
    }
}

- (BOOL)openTun:(id<DropoandroidTunOptions>)options ret0_:(int32_t *)descriptor error:(NSError **)error {
    NEPacketTunnelNetworkSettings *settings =
        [[NEPacketTunnelNetworkSettings alloc] initWithTunnelRemoteAddress:@"127.0.0.1"];
    settings.MTU = @([options getMTU]);

    NSMutableArray *addresses = [NSMutableArray array];
    NSMutableArray *masks = [NSMutableArray array];
    id<DropoandroidRoutePrefixIterator> prefixes = [options getInet4Address];
    while ([prefixes hasNext]) {
        DropoandroidRoutePrefix *prefix = [prefixes next];
        [addresses addObject:prefix.address];
        [masks addObject:prefix.mask];
    }
    if (addresses.count) {
        NEIPv4Settings *ipv4 = [[NEIPv4Settings alloc] initWithAddresses:addresses subnetMasks:masks];
        if ([options getAutoRoute]) {
            NSArray *included = IPv4Routes([options getInet4RouteAddress]);
            ipv4.includedRoutes = included.count ? included : @[[NEIPv4Route defaultRoute]];
            ipv4.excludedRoutes = IPv4Routes([options getInet4RouteExcludeAddress]);
        }
        settings.IPv4Settings = ipv4;
    }

    addresses = [NSMutableArray array];
    NSMutableArray *lengths = [NSMutableArray array];
    prefixes = [options getInet6Address];
    while ([prefixes hasNext]) {
        DropoandroidRoutePrefix *prefix = [prefixes next];
        [addresses addObject:prefix.address];
        [lengths addObject:@(prefix.prefix)];
    }
    if (addresses.count) {
        NEIPv6Settings *ipv6 = [[NEIPv6Settings alloc] initWithAddresses:addresses networkPrefixLengths:lengths];
        if ([options getAutoRoute]) {
            NSArray *included = IPv6Routes([options getInet6RouteAddress]);
            ipv6.includedRoutes = included.count ? included : @[[NEIPv6Route defaultRoute]];
            ipv6.excludedRoutes = IPv6Routes([options getInet6RouteExcludeAddress]);
        }
        settings.IPv6Settings = ipv6;
    }

    NSError *dnsError = nil;
    NSString *dns = [options getDNSServerAddress:&dnsError].value;
    if (dnsError || !dns.length) {
        if (error) *error = dnsError ?: TunnelError(6, @"Не найден DNS-адрес VPN.");
        return NO;
    }
    settings.DNSSettings = [[NEDNSSettings alloc] initWithServers:@[dns]];
    settings.DNSSettings.matchDomains = @[@""];

    // The synchronous libbox adapter runs on the engine queue, separate from
    // the Network Extension callbacks. Bound the wait before handing over the FD.
    dispatch_semaphore_t applied = dispatch_semaphore_create(0);
    __block NSError *settingsError = nil;
    [self setTunnelNetworkSettings:settings completionHandler:^(NSError *failure) {
        settingsError = failure;
        dispatch_semaphore_signal(applied);
    }];
    if (dispatch_semaphore_wait(applied, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC)) != 0) {
        if (error) *error = TunnelError(7, @"Система не применила настройки VPN вовремя.");
        return NO;
    }
    if (settingsError) {
        if (error) *error = settingsError;
        return NO;
    }
    int32_t fd = DropoandroidAppleTunnelFileDescriptor();
    if (fd < 0) {
        if (error) *error = TunnelError(8, @"Система не открыла интерфейс VPN.");
        return NO;
    }
    if (descriptor) *descriptor = fd;
    return YES;
}

- (BOOL)startDefaultInterfaceMonitor:(id<DropoandroidInterfaceUpdateListener>)listener error:(NSError **)error {
    [self closeDefaultInterfaceMonitor:nil error:NULL];
    nw_path_monitor_t monitor = nw_path_monitor_create();
    self.pathMonitor = monitor;
    dispatch_queue_t queue = dispatch_queue_create("in.droponevedimka.dropo.path", DISPATCH_QUEUE_SERIAL);
    dispatch_semaphore_t initialPath = dispatch_semaphore_create(0);
    __block BOOL initial = YES;
    __weak DropoPacketTunnelProvider *weakSelf = self;
    __weak nw_path_monitor_t weakMonitor = monitor;
    nw_path_monitor_set_update_handler(monitor, ^(nw_path_t path) {
        DropoPacketTunnelProvider *provider = weakSelf;
        if (!provider || provider.pathMonitor != weakMonitor) return;
        __block NSString *name = @"";
        __block uint32_t index = 0;
        if (nw_path_get_status(path) != nw_path_status_unsatisfied) {
            nw_path_enumerate_interfaces(path, ^bool(nw_interface_t interface) {
                const char *candidate = nw_interface_get_name(interface);
                if (!candidate || strncmp(candidate, "utun", 4) == 0 ||
                    !nw_path_uses_interface_type(path, nw_interface_get_type(interface))) return true;
                name = @(candidate);
                index = nw_interface_get_index(interface);
                return false;
            });
        }
        uint32_t previous = provider.physicalInterfaceIndex;
        provider.physicalInterfaceIndex = index;
        [listener updateDefaultInterface:name interfaceIndex:index ? (int32_t)index : -1
                              isExpensive:nw_path_is_expensive(path)
                            isConstrained:nw_path_is_constrained(path)];
        if (initial) {
            initial = NO;
            dispatch_semaphore_signal(initialPath);
        } else if (previous != index) {
            dispatch_async(provider.engineQueue, ^{
                if (provider.pathMonitor != weakMonitor) return;
                [provider.engine resetNetwork];
                if (index) {
                    [provider.engine setSourceNetwork:name];
                    if (previous) [provider.engine recheckSourceSelection];
                    else [provider.engine startSourceSelection:NULL];
                } else {
                    [provider.engine suspendSourceSelection];
                }
            });
        }
    });
    nw_path_monitor_set_queue(monitor, queue);
    nw_path_monitor_start(monitor);
    if (dispatch_semaphore_wait(initialPath, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) != 0) {
        [self closeDefaultInterfaceMonitor:nil error:NULL];
        if (error) *error = TunnelError(9, @"Система не определила маршрут к интернету.");
        return NO;
    }
    return YES;
}

- (BOOL)closeDefaultInterfaceMonitor:(id<DropoandroidInterfaceUpdateListener>)listener error:(NSError **)error {
    nw_path_monitor_t monitor = self.pathMonitor;
    self.pathMonitor = nil;
    self.physicalInterfaceIndex = 0;
    if (monitor) nw_path_monitor_cancel(monitor);
    return YES;
}

- (BOOL)autoDetectInterfaceControl:(int32_t)fd error:(NSError **)error {
    // The XHTTP transport uses this hook for its Internet sockets. libbox
    // handles ordinary and loopback sockets with its address-aware binder.
    uint32_t index = self.physicalInterfaceIndex;
    struct sockaddr_storage address = {0};
    socklen_t length = sizeof(address);
    if (index && getsockname(fd, (struct sockaddr *)&address, &length) == 0) {
        if (address.ss_family == AF_INET &&
            setsockopt(fd, IPPROTO_IP, IP_BOUND_IF, &index, sizeof(index)) == 0) return YES;
        if (address.ss_family == AF_INET6 &&
            setsockopt(fd, IPPROTO_IPV6, IPV6_BOUND_IF, &index, sizeof(index)) == 0) return YES;
    }
    if (error) *error = TunnelError(10, @"Не удалось привязать соединение к физической сети.");
    return NO;
}

- (id<DropoandroidNetworkInterfaceIterator>)getInterfaces:(NSError **)error {
    return DropoandroidAppleNetworkInterfaces(error);
}

- (BOOL)underNetworkExtension { return YES; }
- (BOOL)includeAllNetworks { return NO; }
- (BOOL)usePlatformAutoDetectInterfaceControl { return NO; }
- (BOOL)useProcFS { return NO; }
- (id<DropoandroidLocalDNSTransport>)localDNSTransport { return nil; }
- (id<DropoandroidStringIterator>)systemCertificates { return nil; }
- (DropoandroidWIFIState *)readWIFIState { return nil; }
- (void)clearDNSCache {}
- (BOOL)sendNotification:(DropoandroidNotification *)notification error:(NSError **)error { return YES; }
- (BOOL)cancelNotification:(NSString *)identifier typeID:(int32_t)typeID error:(NSError **)error { return YES; }

- (DropoandroidConnectionOwner *)findConnectionOwner:(int32_t)protocol
                                      sourceAddress:(NSString *)sourceAddress sourcePort:(int32_t)sourcePort
                                 destinationAddress:(NSString *)destinationAddress destinationPort:(int32_t)destinationPort
                                              error:(NSError **)error {
    if (error) *error = TunnelError(11, @"Apple VPN не предоставляет данные о владельце соединения.");
    return nil;
}

- (BOOL)serviceStop:(NSError **)error {
    dispatch_async(self.engineQueue, ^{
        [self closeEngine];
        [self cancelTunnelWithError:nil];
    });
    return YES;
}

- (BOOL)serviceReload:(NSError **)error {
    if (error) *error = TunnelError(12, @"Переподключитесь в DropoVPN для обновления туннеля.");
    return NO;
}

- (DropoandroidSystemProxyStatus *)getSystemProxyStatus:(NSError **)error {
    return [DropoandroidSystemProxyStatus new];
}

- (BOOL)setSystemProxyEnabled:(BOOL)enabled error:(NSError **)error {
    if (error) *error = TunnelError(13, @"Системный прокси недоступен в этом туннеле.");
    return NO;
}

- (void)writeDebugMessage:(NSString *)message {
    os_log_debug(OS_LOG_DEFAULT, "Dropo VPN: %{private}@", message);
}
@end

#if TARGET_OS_OSX
int main(int argc, const char *argv[]) {
    @autoreleasepool {
        [NEProvider startSystemExtensionMode];
    }
    dispatch_main();
}
#endif
