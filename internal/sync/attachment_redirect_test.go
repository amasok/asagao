package sync

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

func noProxy(*http.Request) (*url.URL, error) { return nil, nil }

// trust makes client take the certificate of srv, which httptest made.
func trust(client *http.Client, srv *httptest.Server) *http.Client {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	t := client.Transport.(*guardedTransport)
	for _, tr := range []*http.Transport{t.direct, t.proxied} {
		tr.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return client
}

// A download follows a redirect (a signed URL may send one) and carries no token.
func TestDownloadFollowsRedirectWithoutToken(t *testing.T) {
	check := func(r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("%s carries credentials", r.URL)
		}
	}
	store := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check(r)
		w.Write([]byte("img"))
	}))
	defer store.Close()
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check(r)
		http.Redirect(w, r, store.URL+"/file", http.StatusFound)
	}))
	defer first.Close()
	client := trust(newDownloadClient(noProxy, netip.Addr.IsLoopback), first)
	if b, err := download(context.Background(), client, first.URL); err != nil || string(b) != "img" {
		t.Fatalf("download = %q, %v", b, err)
	}
}

// What is not https is not asked for, whether it is the URL given or a redirect's.
func TestDownloadRefusesPlainHTTP(t *testing.T) {
	var asked atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Write([]byte("inner"))
	}))
	defer plain.Close()
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/file?sig=secret", http.StatusFound)
	}))
	defer first.Close()
	client := trust(newDownloadClient(noProxy, netip.Addr.IsLoopback), first)
	for _, u := range []string{plain.URL, first.URL} {
		b, err := download(context.Background(), client, u)
		if !errors.Is(err, errNotHTTPS) {
			t.Errorf("%s: %q, %v", u, b, err)
			continue
		}
		if msg := i18n.Message(i18n.En, withoutURL(err)); !strings.Contains(msg, "not https") || strings.Contains(msg, "secret") {
			t.Errorf("%s: message %q", u, msg)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the http server was asked %d times", n)
	}
}

// The client asagao uses does not reach this computer: neither by its address, nor by a
// name whose address is found only when connecting.
func TestDownloadRefusesInnerAddresses(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			asked.Add(1)
		}
	}
	srv.StartTLS()
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	if _, err := httpDownload(context.Background(), srv.URL); !errors.Is(err, errInnerPlace) {
		t.Errorf("%s: %v", srv.URL, err)
	}
	// (the name is given to the transport under the check of names)
	tr := newDownloadClient(noProxy, outerAddr).Transport.(*guardedTransport)
	for _, host := range []string{"localhost", "127.0.0.1"} {
		conn, err := tr.direct.DialContext(context.Background(), "tcp", net.JoinHostPort(host, port))
		if !errors.Is(err, errInnerPlace) {
			t.Errorf("dialing %s: %v", host, err)
		}
		if conn != nil {
			conn.Close()
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("%d connections were made", n)
	}
}

// A proxy may be at an inner address, but is not asked for an inner one.
func TestDownloadThroughProxy(t *testing.T) {
	store := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("img")) }))
	defer store.Close()
	var asked atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Method != http.MethodConnect || r.Host != "example.com:443" {
			t.Errorf("the proxy got %s %s", r.Method, r.Host)
		}
		out, err := net.Dial("tcp", store.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer out.Close()
		w.WriteHeader(http.StatusOK)
		in, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer in.Close()
		go func() { _, _ = io.Copy(out, in) }()
		_, _ = io.Copy(in, out)
	}))
	defer proxy.Close()
	at, _ := url.Parse(proxy.URL)
	client := trust(newDownloadClient(http.ProxyURL(at), outerAddr), store)
	defer client.CloseIdleConnections()
	// (the certificate of httptest is for example.com)
	if b, err := download(context.Background(), client, "https://example.com/file"); err != nil || string(b) != "img" {
		t.Fatalf("through the proxy: %q, %v", b, err)
	}
	for _, u := range []string{
		"https://127.0.0.1/", "https://[::1]/", "https://10.0.0.1/", "https://169.254.169.254/latest", "https://localhost/",
		"https://LOCALHOST./", "https://a.localhost/", "https://127.1/", "https://2130706433/", "https://0x7f000001/",
		"https://[::ffff:127.0.0.1]/", "https://127.0.0.1./",
	} {
		if _, err := download(context.Background(), client, u); !errors.Is(err, errInnerPlace) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the proxy was asked %d times", n)
	}
}

func TestOuterAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "64:ff9b::808:808": true, "::ffff:8.8.8.8": true,
		"127.0.0.1": false, "127.8.8.8": false, "::1": false, "0.0.0.0": false, "::": false,
		"10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "fd00::1": false,
		"169.254.169.254": false, "fe80::1": false, "fe80::1%en0": false, "224.0.0.1": false, "ff02::1": false,
		"::ffff:10.0.0.1": false, "64:ff9b::a00:1": false, "64:ff9b::7f00:1": false,
	} {
		if got := outerAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("outerAddr(%s) = %v", addr, got)
		}
	}
}
