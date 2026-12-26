package sync

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// The URL of an attachment comes from outside, and may redirect: it must not make asagao
// ask this computer or the network it is in. Only https is followed, and only to addresses
// that are not this computer's, private or link-local.

var (
	errNotHTTPS   = i18n.Errorf(tNotHTTPS)
	errInnerPlace = i18n.Errorf(tInnerPlace)
)

var downloadClient = newDownloadClient(http.ProxyFromEnvironment, outerAddr)

func httpDownload(ctx context.Context, url string) ([]byte, error) {
	return download(ctx, downloadClient, url)
}

func download(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachmentSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAttachmentSize {
		return nil, i18n.Errorf(tFileTooLarge)
	}
	return data, nil
}

// newDownloadClient is a client that sends each request, redirects included, through
// proxy's answer for it, or to an address that allowed takes.
func newDownloadClient(proxy func(*http.Request) (*url.URL, error), allowed func(netip.Addr) bool) *http.Client {
	t := &guardedTransport{
		proxy: proxy, allowed: allowed,
		direct: &http.Transport{
			ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 90 * time.Second,
		},
	}
	t.proxied = t.direct.Clone()
	t.proxied.Proxy = proxy
	t.direct.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: t.control}).DialContext
	return &http.Client{Timeout: 2 * time.Minute, Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return t.check(req.URL)
	}}
}

// guardedTransport refuses what is not https, and the addresses that are not allowed. The
// proxy the user set may be at such an address (a company's is), so the connections to it
// are not looked at: it is the one that finds the server's address.
type guardedTransport struct {
	proxy           func(*http.Request) (*url.URL, error)
	allowed         func(netip.Addr) bool
	direct, proxied *http.Transport
}

func (t *guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.check(req.URL); err != nil {
		return nil, err
	}
	p, err := t.proxy(req)
	if err != nil {
		return nil, err
	}
	if p != nil {
		return t.proxied.RoundTrip(req)
	}
	return t.direct.RoundTrip(req)
}

// CloseIdleConnections is what http.Client.CloseIdleConnections looks for.
func (t *guardedTransport) CloseIdleConnections() {
	t.direct.CloseIdleConnections()
	t.proxied.CloseIdleConnections()
}

// check is what u itself tells, before any name is looked up: behind a proxy, all there is.
func (t *guardedTransport) check(u *url.URL) error {
	if u.Scheme != "https" {
		return errNotHTTPS
	}
	host := strings.ToLower(strings.TrimRight(u.Hostname(), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		if !t.allowed(ip) {
			return errInnerPlace
		}
		return nil
	}
	last := host[strings.LastIndexByte(host, '.')+1:]
	if last == "localhost" || last == "" || last[0] >= '0' && last[0] <= '9' {
		return errInnerPlace // (127.1, 0x7f000001 and 2130706433 are 127.0.0.1 to some)
	}
	return nil
}

// control sees the address found for the name, just before connecting to it: a name cannot
// answer one address to a check and another to the connection.
func (t *guardedTransport) control(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil || !t.allowed(a.Addr()) {
		return errInnerPlace
	}
	return nil
}

// nat64 holds the IPv4 addresses as an IPv6-only network reaches them (RFC 6052).
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// outerAddr reports whether ip is neither this computer's nor of the network it is in.
// 100.64.0.0/10 and 198.18.0.0/15 are let through on purpose: some companies' VPNs and
// filters answer such an address for any name outside.
func outerAddr(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	return ip.IsValid() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() && !ip.IsMulticast()
}
