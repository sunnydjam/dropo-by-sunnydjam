package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// An explicit mixed-proxy request bypasses Windows' interface selection.
// Inspect the system route without sending application traffic down that path.
func telegramQuickCheckSystemRoute(configPath string) func(context.Context, string) error {
	config, err := readJSONConfig(configPath)
	if err != nil {
		return nil
	}
	inbounds, _ := config["inbounds"].([]any)
	for _, raw := range inbounds {
		in, _ := raw.(map[string]any)
		tun, _ := in["interface_name"].(string)
		if in["type"] != "tun" || in["auto_route"] != true || tun == "" {
			continue
		}
		return func(parent context.Context, target string) error {
			ctx, cancel := context.WithTimeout(parent, 3*time.Second)
			defer cancel()
			u, err := url.Parse(target)
			if err != nil {
				return err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", u.Hostname())
			if err != nil || len(ips) == 0 {
				return fmt.Errorf("Прокси ответил. DNS Windows не подтвердил IPv4 для %s", u.Hostname())
			}
			for _, ip := range ips {
				var index uint32
				if err := windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: ip.As4()}, &index); err != nil {
					return fmt.Errorf("Прокси ответил. Windows не подтвердила маршрут к %s", ip)
				}
				iface, err := net.InterfaceByIndex(int(index))
				if err != nil {
					return fmt.Errorf("Прокси ответил. Не удалось определить интерфейс для %s", ip)
				}
				if !strings.EqualFold(iface.Name, tun) {
					return fmt.Errorf("Прокси ответил. Для %s Windows выбрала «%s», активный VPN использует «%s»", ip, iface.Name, tun)
				}
			}
			return nil
		}
	}
	return nil
}
