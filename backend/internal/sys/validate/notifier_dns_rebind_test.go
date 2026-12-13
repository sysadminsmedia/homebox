package validate

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// startRebindingDNS runs a minimal UDP DNS responder that answers the first
// publicAnswers A queries with a public address and every later one with
// 127.0.0.1, and points net.DefaultResolver at it for the duration of the test.
func startRebindingDNS(t *testing.T, publicAnswers int32) *atomic.Int32 {
	t.Helper()

	dns, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dns.Close() })

	var aQueries atomic.Int32
	go func() {
		buf := make([]byte, 1500)
		for {
			n, addr, err := dns.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 20 {
				continue
			}
			qend := 12
			for qend < n && buf[qend] != 0 {
				qend += int(buf[qend]) + 1
			}
			qend += 5
			if qend > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(buf[qend-4 : qend-2])
			answer := make([]byte, 0, qend+16)
			answer = append(answer, buf[:qend]...)
			answer[2], answer[3] = 0x81, 0x80
			answer[6], answer[7] = 0, 0
			answer[8], answer[9], answer[10], answer[11] = 0, 0, 0, 0
			if qtype == 1 {
				ip := []byte{93, 184, 216, 34}
				if aQueries.Add(1) > publicAnswers {
					ip = []byte{127, 0, 0, 1}
				}
				answer[7] = 1
				answer = append(answer, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
				answer = append(answer, ip...)
			}
			_, _ = dns.WriteTo(answer, addr)
		}
	}()

	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", dns.LocalAddr().String())
	}}
	t.Cleanup(func() { net.DefaultResolver = previous })

	return &aQueries
}

// TestSendNotifierMessage_SMTPDNSRebinding guards against SSRF via DNS rebinding on
// non-HTTP notifier transports. Validation sees a public address; if the SMTP
// service were left to resolve the name itself at dial time it would get
// 127.0.0.1 and connect to a blocked destination.
func TestSendNotifierMessage_SMTPDNSRebinding(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	hit := make(chan struct{}, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			hit <- struct{}{}
			_ = conn.Close()
		}
	}()

	// One public answer for ValidateNotifierURL; everything after rebinds.
	startRebindingDNS(t, 1)

	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	rawURL := fmt.Sprintf("smtp://rebind.test:%s/?fromAddress=a%%40example.com&toAddresses=b%%40example.com&encryption=None&timeout=2s", port)
	cfg := &config.NotifierConf{BlockBogonNets: true, BlockCloudMetadata: true, BlockLocalhost: true, BlockLocalNets: true}

	if err := ValidateNotifierURL(strings.Replace(rawURL, "rebind.test", "127.0.0.1", 1), cfg); err == nil {
		t.Fatal("direct loopback URL unexpectedly allowed")
	}

	sendErr := SendNotifierMessage(rawURL, "test", cfg)

	select {
	case <-hit:
		t.Fatalf("blocked loopback listener was reached via SMTP after DNS rebinding (send error: %v)", sendErr)
	case <-time.After(500 * time.Millisecond):
	}

	if sendErr == nil {
		t.Fatal("expected delivery to fail once the host rebinds to loopback")
	}
}
