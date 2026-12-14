//go:build windows

package winnet

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	networkConnectionsRegKey = `SYSTEM\CurrentControlSet\Control\Network\{4D36E972-E325-11CE-BFC1-08002BE10318}`
	tcpipInterfacesRegKey    = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces`
)

type connectionMeta struct {
	name string
	pnp  string
}

type systemAdapterSource struct {
	runner Runner
}

func newSystemAdapterSource() AdapterSource {
	return &systemAdapterSource{runner: execRunner{}}
}

// All enumerates every adapter that has both a network connection entry and a
// TCP/IP interface entry. DNS settings are read from the interface registry
// key, which works without elevation and without localised netsh parsing.
func (s *systemAdapterSource) All(ctx context.Context) ([]Adapter, error) {
	connections, err := readConnectionMeta()
	if err != nil {
		return nil, err
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, tcpipInterfacesRegKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("TCP/IP arayüz kayıtları açılamadı: %w", err)
	}
	subKeys, err := key.ReadSubKeyNames(-1)
	_ = key.Close()
	if err != nil {
		return nil, fmt.Errorf("TCP/IP arayüzleri listelenemedi: %w", err)
	}
	ifaceMeta := make(map[string]ifaceInfo)
	for _, info := range currentInterfaces() {
		ifaceMeta[strings.ToLower(info.name)] = info
	}

	out := make([]Adapter, 0, len(subKeys))
	for _, guid := range subKeys {
		meta, ok := connections[strings.ToUpper(guid)]
		if !ok || strings.TrimSpace(meta.name) == "" {
			continue
		}
		ik, openErr := registry.OpenKey(registry.LOCAL_MACHINE, tcpipInterfacesRegKey+`\`+guid, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		nameServer, _, _ := ik.GetStringValue("NameServer")
		dhcpNameServer, _, _ := ik.GetStringValue("DhcpNameServer")
		_ = ik.Close()

		wasAutomatic := strings.TrimSpace(nameServer) == ""
		original := parseServerList(nameServer)
		if wasAutomatic {
			original = parseServerList(dhcpNameServer)
		}
		guidUpper := strings.ToUpper(strings.Trim(guid, "{}"))
		adapter := Adapter{
			Name:            meta.name,
			InterfaceGuid:   "{" + guidUpper + "}",
			Description:     meta.pnp,
			WasAutomatic:    wasAutomatic,
			OriginalServers: original,
		}
		if iface, ok := ifaceMeta[strings.ToLower(meta.name)]; ok {
			adapter.InterfaceIndex = iface.index
			adapter.IPv4Addresses = iface.v4
		}
		out = append(out, adapter)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Active selects adapters that currently carry the IPv4 default route, ordered
// by route metric. If the route table cannot be parsed it falls back to every
// up, non-loopback adapter with a non-link-local IPv4 address.
func (s *systemAdapterSource) Active(ctx context.Context) ([]Adapter, error) {
	all, err := s.All(ctx)
	if err != nil {
		return nil, err
	}
	routes := s.defaultRoutes(ctx)

	up := make(map[string]ifaceInfo)
	for _, iface := range currentInterfaces() {
		if !iface.up || iface.loopback {
			continue
		}
		v4, _ := interfaceIPv4(iface.iface)
		if len(v4) == 0 {
			continue
		}
		iface.v4 = v4
		up[strings.ToLower(iface.name)] = iface
	}

	type candidate struct {
		adapter Adapter
		metric  int
		has     bool
	}
	var candidates []candidate
	seen := make(map[string]bool)
	for _, adapter := range all {
		key := strings.ToLower(adapter.Name)
		iface, ok := up[key]
		if !ok {
			continue
		}
		metric, has := routeMetricForIPs(routes, iface.v4)
		if !has {
			continue
		}
		next := adapter.Clone()
		next.InterfaceIndex = iface.index
		next.IPv4Addresses = iface.v4
		next.RouteMetric = metric
		candidates = append(candidates, candidate{adapter: next, metric: metric, has: true})
		seen[key] = true
	}
	// Include up adapters with a default route even if no registry connection
	// entry matched (rare, but keeps the feature usable in all environments).
	for key, iface := range up {
		if seen[key] {
			continue
		}
		metric, has := routeMetricForIPs(routes, iface.v4)
		if !has {
			continue
		}
		candidates = append(candidates, candidate{
			adapter: Adapter{
				Name:           iface.name,
				InterfaceIndex: iface.index,
				WasAutomatic:   true,
				IPv4Addresses:  iface.v4,
				RouteMetric:    metric,
			},
			metric: metric,
			has:    true,
		})
		seen[key] = true
	}
	if len(candidates) == 0 {
		for key, iface := range up {
			if seen[key] {
				continue
			}
			if !hasUsableIPv4(iface.v4) {
				continue
			}
			candidates = append(candidates, candidate{
				adapter: Adapter{
					Name:           iface.name,
					InterfaceIndex: iface.index,
					WasAutomatic:   true,
					IPv4Addresses:  iface.v4,
				},
				metric: -1,
			})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		mi, mj := candidates[i].metric, candidates[j].metric
		if !candidates[i].has {
			mi = int(^uint(0) >> 1)
		}
		if !candidates[j].has {
			mj = int(^uint(0) >> 1)
		}
		if mi != mj {
			return mi < mj
		}
		return strings.ToLower(candidates[i].adapter.Name) < strings.ToLower(candidates[j].adapter.Name)
	})

	out := make([]Adapter, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.adapter)
	}
	return out, nil
}

func (s *systemAdapterSource) defaultRoutes(ctx context.Context) map[string]int {
	out := make(map[string]int)
	if s.runner == nil {
		return out
	}
	data, err := s.runner.Run(ctx, "route", "print", "-4")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		ip := net.ParseIP(fields[3])
		if ip == nil || ip.To4() == nil {
			continue
		}
		metric, convErr := strconv.Atoi(fields[4])
		if convErr != nil {
			continue
		}
		key := ip.To4().String()
		if old, exists := out[key]; !exists || metric < old {
			out[key] = metric
		}
	}
	return out
}

func routeMetricForIPs(routes map[string]int, ips []string) (int, bool) {
	best := -1
	for _, raw := range ips {
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			continue
		}
		metric, ok := routes[ip.To4().String()]
		if !ok {
			continue
		}
		if best < 0 || metric < best {
			best = metric
		}
	}
	return best, best >= 0
}

func hasUsableIPv4(ips []string) bool {
	for _, raw := range ips {
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			continue
		}
		v4 := ip.To4()
		if v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
			continue
		}
		return true
	}
	return false
}

func readConnectionMeta() (map[string]connectionMeta, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, networkConnectionsRegKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, fmt.Errorf("ağ bağlantıları kayıtları açılamadı: %w", err)
	}
	subKeys, err := key.ReadSubKeyNames(-1)
	_ = key.Close()
	if err != nil {
		return nil, fmt.Errorf("ağ bağlantıları listelenemedi: %w", err)
	}
	out := make(map[string]connectionMeta)
	for _, sub := range subKeys {
		if len(sub) < 38 || !strings.HasPrefix(sub, "{") {
			continue
		}
		ck, openErr := registry.OpenKey(registry.LOCAL_MACHINE, networkConnectionsRegKey+`\`+sub+`\Connection`, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		name, _, _ := ck.GetStringValue("Name")
		pnp, _, _ := ck.GetStringValue("PnpInstanceID")
		_ = ck.Close()
		if strings.TrimSpace(name) == "" {
			continue
		}
		out[strings.ToUpper(sub)] = connectionMeta{name: name, pnp: pnp}
	}
	return out, nil
}

type ifaceInfo struct {
	name     string
	index    int
	iface    net.Interface
	up       bool
	loopback bool
	v4       []string
}

func currentInterfaces() []ifaceInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]ifaceInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		info := ifaceInfo{
			name:     iface.Name,
			index:    iface.Index,
			iface:    iface,
			up:       iface.Flags&net.FlagUp != 0,
			loopback: iface.Flags&net.FlagLoopback != 0,
		}
		info.v4, _ = interfaceIPv4(iface)
		out = append(out, info)
	}
	return out
}

func interfaceIPv4(iface net.Interface) ([]string, []net.IP) {
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, nil
	}
	var out []string
	var ips []net.IP
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil || ip.To4() == nil {
			continue
		}
		v4 := ip.To4()
		out = append(out, v4.String())
		ips = append(ips, v4)
	}
	return out, ips
}

func parseServerList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(fields))
	seen := make(map[string]bool)
	for _, field := range fields {
		ip := net.ParseIP(strings.TrimSpace(field))
		if ip == nil {
			continue
		}
		norm := ip.String()
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}
