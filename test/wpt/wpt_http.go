package wpt

import (
	"context"
	"net"
	"net/http"
	"time"
)

func wptLocalhostTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err == nil && isLocalhostHost(host) {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return dialer.DialContext(ctx, network, addr)
	}
	return tr
}

func wptHTTPClient() *http.Client {
	return &http.Client{Transport: wptLocalhostTransport()}
}
