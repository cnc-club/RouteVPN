package engine

import (
	"context"
	"errors"
	"net/netip"
	"runtime"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/logger"
)

type platform struct{ device *packetDevice }

var unsupported = errors.New("not available in the VPN extension")

func (p *platform) Initialize(adapter.NetworkManager) error { return nil }
func (p *platform) UsePlatformInterface() bool              { return true }
func (p *platform) OpenInterface(o *tun.Options, _ option.TunPlatformOptions) (tun.Tun, error) {
	o.Name = "routevpn"
	return p.device, nil
}
func (p *platform) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }
func (p *platform) UnderNetworkExtension() bool                            { return runtime.GOOS == "ios" }
func (p *platform) UnderAppStore() bool                                    { return true }
func (p *platform) NetworkExtensionIncludeAllNetworks() bool               { return false }
func (p *platform) UsePlatformAutoDetectInterfaceControl() bool            { return false }
func (p *platform) AutoDetectInterfaceControl(int) error                   { return unsupported }
func (p *platform) UsePlatformDefaultInterfaceMonitor() bool               { return true }
func (p *platform) CreateDefaultInterfaceMonitor(logger.Logger) tun.DefaultInterfaceMonitor {
	return nil
}
func (p *platform) UsePlatformNetworkInterfaces() bool                     { return true }
func (p *platform) NetworkInterfaces() ([]adapter.NetworkInterface, error) { return nil, nil }
func (p *platform) ClearDNSCache()                                         {}
func (p *platform) RequestPermissionForWIFIState() error                   { return unsupported }
func (p *platform) ReadWIFIState(context.Context) adapter.WIFIState        { return adapter.WIFIState{} }
func (p *platform) UsePlatformWIFIMonitor() bool                           { return false }
func (p *platform) UsePlatformConnectionOwnerFinder() bool                 { return false }
func (p *platform) FindConnectionOwner(*adapter.FindConnectionOwnerRequest) (*adapter.ConnectionOwner, error) {
	return nil, unsupported
}
func (p *platform) UsePlatformNotification() bool                             { return false }
func (p *platform) SendNotification(*adapter.Notification) error              { return unsupported }
func (p *platform) CancelNotification(string, int32) error                    { return unsupported }
func (p *platform) MyInterfaceAddress() []netip.Addr                          { return nil }
func (p *platform) UsePlatformNeighborResolver() bool                         { return false }
func (p *platform) StartNeighborMonitor(adapter.NeighborUpdateListener) error { return unsupported }
func (p *platform) CloseNeighborMonitor(adapter.NeighborUpdateListener) error { return nil }
func (p *platform) UsePlatformShell() bool                                    { return false }
func (p *platform) CheckPlatformShell() error                                 { return unsupported }
func (p *platform) OpenShellSession(*adapter.PlatformUser, string, []string, string, int32, int32) (adapter.ShellSession, error) {
	return nil, unsupported
}
func (p *platform) LookupUser(string) (*adapter.PlatformUser, error) { return nil, unsupported }
func (p *platform) LookupSFTPServer() (string, error)                { return "", unsupported }
func (p *platform) ReadSystemSSHHostKey() ([]byte, error)            { return nil, unsupported }
func (p *platform) TailscaleHostname() string                        { return "" }
func (p *platform) UsePlatformBridge() bool                          { return false }
func (p *platform) CreateBridge(adapter.BridgeOptions) (adapter.BridgeSession, error) {
	return nil, unsupported
}
