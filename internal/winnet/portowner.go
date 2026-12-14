package winnet

import (
	"context"
	"encoding/csv"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// LookupPortOwner identifies the process holding a UDP or TCP port. It returns
// an empty string when the owner cannot be determined. The result is suitable
// for logs, e.g. "PID 1234 (svchost.exe)".
func LookupPortOwner(port int, network string) string {
	if port <= 0 || port > 65535 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	data, err := execRunner{}.Run(ctx, "netstat", "-ano")
	if err != nil {
		return ""
	}
	pid := ParseNetstatOwner(string(data), port, network)
	if pid <= 0 {
		return ""
	}
	name := lookupProcessName(ctx, pid)
	if name != "" {
		return fmt.Sprintf("PID %d (%s)", pid, name)
	}
	return fmt.Sprintf("PID %d", pid)
}

// ParseNetstatOwner extracts the owning PID for the local port from
// "netstat -ano" output. network may be "udp", "tcp", a variant such as "udp4",
// or empty/"any" to match both protocols.
func ParseNetstatOwner(output string, port int, network string) int {
	if port <= 0 {
		return 0
	}
	want := strings.ToLower(strings.TrimSpace(network))
	if len(want) > 3 {
		want = want[:3]
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		if want != "" && want != "any" && proto != want {
			continue
		}
		if proto == "tcp" && len(fields) < 5 {
			continue
		}
		_, portText, err := net.SplitHostPort(fields[1])
		if err != nil {
			continue
		}
		localPort, err := strconv.Atoi(portText)
		if err != nil || localPort != port {
			continue
		}
		pid, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil || pid <= 0 {
			continue
		}
		return pid
	}
	return 0
}

func lookupProcessName(ctx context.Context, pid int) string {
	data, err := execRunner{}.Run(ctx, "tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH")
	if err != nil {
		return ""
	}
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.FieldsPerRecord = -1
	for {
		record, readErr := reader.Read()
		if readErr != nil {
			break
		}
		if len(record) == 0 {
			continue
		}
		name := strings.TrimSpace(record[0])
		if name == "" || strings.HasPrefix(strings.ToUpper(name), "INFO:") {
			continue
		}
		return name
	}
	return ""
}
