package activedirectory

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"net"
	"strings"
	"time"
)

type DNSHealth struct {
	Status   Status `json:"status"`
	Resolver string `json:"resolver"`
	Host     string `json:"host"`
	LDAP     string `json:"ldap"`
	Kerberos string `json:"kerberos"`
}

type TimeHealth struct {
	Status        Status   `json:"status"`
	Reference     string   `json:"reference"`
	OffsetSeconds *float64 `json:"offsetSeconds,omitempty"`
	Message       string   `json:"message,omitempty"`
	Source        string   `json:"source,omitempty"`
	LastSync      string   `json:"lastSync,omitempty"`
	Service       string   `json:"service,omitempty"`
}

func readTimeStatus(ctx context.Context, commands CommandRunner, host string, result *TimeHealth) {
	if !validHost(host) {
		return
	}
	const script = `$ErrorActionPreference = 'Stop'
$out = [ordered]@{ source = ''; lastSync = ''; service = '' }
try { $out.service = [string](Get-Service -ComputerName $env:ADHC_CONTROLLER -Name W32Time -ErrorAction Stop).Status } catch {}
try {
  $exe = Join-Path $env:WINDIR 'System32\w32tm.exe'
  $lines = & $exe /query ("/computer:" + $env:ADHC_CONTROLLER) /status 2>$null
  foreach ($line in $lines) {
    if ($line -match '^Source:\s*(.+)$') { $out.source = $Matches[1].Trim() }
    if ($line -match '^Last Successful Sync Time:\s*(.+)$') { $out.lastSync = $Matches[1].Trim() }
  }
} catch {}
$out | ConvertTo-Json -Compress`
	process, err := commands.Run(ctx, CommandSpec{Executable: "powershell.exe", Args: []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script}, Environment: map[string]string{"ADHC_CONTROLLER": host}, MaxOutputBytes: DefaultMaxOutputBytes})
	if err != nil || process.ExitCode != 0 {
		return
	}
	var payload struct {
		Source   string `json:"source"`
		LastSync string `json:"lastSync"`
		Service  string `json:"service"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(process.Stdout)), &payload) != nil {
		return
	}
	result.Source = SafeText(payload.Source, 253)
	result.LastSync = SafeText(payload.LastSync, 128)
	result.Service = SafeText(payload.Service, 64)
	if result.Source == "" || result.LastSync == "" || result.Service == "" {
		result.Status = AggregateStatus(result.Status, StatusUnknown)
	}
	if result.Service != "" && !strings.EqualFold(result.Service, "Running") {
		result.Status = AggregateStatus(result.Status, StatusWarning)
	}
}

// DNS queries use the configured resolver on the workstation running the app.
func checkDNS(ctx context.Context, domain, controller string) *DNSHealth {
	result := &DNSHealth{Status: StatusUnknown, Resolver: "system", Host: "UNKNOWN", LDAP: "UNKNOWN", Kerberos: "UNKNOWN"}
	if !validHost(domain) || !validHost(controller) {
		return result
	}
	_, err := net.DefaultResolver.LookupHost(ctx, controller)
	if err == nil {
		result.Host = "OK"
	}
	check := func(service string) string {
		_, records, err := net.DefaultResolver.LookupSRV(ctx, service, "tcp", domain)
		if err != nil {
			return "UNKNOWN"
		}
		for _, record := range records {
			if strings.EqualFold(strings.TrimSuffix(record.Target, "."), strings.TrimSuffix(controller, ".")) {
				return "OK"
			}
		}
		return "WARNING"
	}
	result.LDAP = check("ldap")
	result.Kerberos = check("kerberos")
	if result.Host == "OK" && result.LDAP == "OK" && result.Kerberos == "OK" {
		result.Status = StatusOK
	} else if result.LDAP == "WARNING" || result.Kerberos == "WARNING" {
		result.Status = StatusWarning
	}
	return result
}

// Compare the remote NTP clock with this workstation using an SNTP exchange.
func checkTime(ctx context.Context, host string) *TimeHealth {
	result := &TimeHealth{Status: StatusUnknown, Reference: "local workstation", Message: "NTP response unavailable"}
	if !validHost(host) {
		return result
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(host, "123"))
	if err != nil {
		return result
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	request := make([]byte, 48)
	request[0] = 0x23
	started := time.Now()
	binary.BigEndian.PutUint32(request[40:44], uint32(started.Unix()+2208988800))
	binary.BigEndian.PutUint32(request[44:48], uint32((uint64(started.Nanosecond())<<32)/1000000000))
	if _, err = conn.Write(request); err != nil {
		return result
	}
	response := make([]byte, 48)
	if n, err := conn.Read(response); err != nil || n < 48 {
		return result
	}
	finished := time.Now()
	mode, stratum := response[0]&7, response[1]
	if mode != 4 || stratum == 0 || stratum > 15 || response[0]>>6 == 3 || !bytes.Equal(response[24:32], request[40:48]) {
		return result
	}
	stamp := func(data []byte) time.Time {
		seconds := int64(binary.BigEndian.Uint32(data[:4])) - 2208988800
		nanos := int64(uint64(binary.BigEndian.Uint32(data[4:])) * 1000000000 >> 32)
		return time.Unix(seconds, nanos)
	}
	receive, transmit := stamp(response[32:40]), stamp(response[40:48])
	if receive.IsZero() || transmit.IsZero() || binary.BigEndian.Uint64(response[32:40]) == 0 || binary.BigEndian.Uint64(response[40:48]) == 0 {
		return result
	}
	offset := (receive.Sub(started).Seconds() + transmit.Sub(finished).Seconds()) / 2
	result.OffsetSeconds = &offset
	result.Message = ""
	result.Status = StatusOK
	if math.Abs(offset) >= 300 {
		result.Status = StatusCritical
	} else if math.Abs(offset) >= 30 {
		result.Status = StatusWarning
	}
	return result
}
