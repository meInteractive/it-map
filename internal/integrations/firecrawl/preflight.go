package firecrawl

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var excludedNetworks = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var ErrPreflightDNS = fmt.Errorf("source DNS lookup failed: %w", ErrNetwork)
var ErrPreflightConnection = fmt.Errorf("could not establish source connection: %w", ErrNetwork)

var ErrPreflightTLS = fmt.Errorf("source TLS verification failed: %w", ErrNetwork)
var ErrPreflightTimeout = fmt.Errorf("source check timed out: %w", ErrNetwork)
var ErrPreflightRedirect = errors.New("source redirect rejected")

type PreflightHTTPError struct {
	Status int
}

func (e *PreflightHTTPError) Error() string { return fmt.Sprintf("source HTTP status %d", e.Status) }
func (e *PreflightHTTPError) Unwrap() error { return ErrTarget }

var globalIPv6 = netip.MustParsePrefix("2000::/3")

// Preflight resolves and checks each redirect before a scrape is reserved.
// Проверка отправляет HEAD без авторизации. Для Сбера при HTTP 500 используется GET.
func Preflight(ctx context.Context, target string, allowedHosts []string) (string, error) {
	dialer := &net.Dialer{}
	return preflight(ctx, target, allowedHosts, net.DefaultResolver.LookupNetIP, dialer.DialContext)
}

type lookupIP func(context.Context, string, string) ([]netip.Addr, error)
type dialIP func(context.Context, string, string) (net.Conn, error)

func preflight(ctx context.Context, target string, allowedHosts []string, lookup lookupIP, dial dialIP) (string, error) {
	for hop := 0; hop < 4; hop++ {
		if !allowedURL(target, allowedHosts) {
			if hop > 0 {
				return "", errors.Join(ErrPreflightRedirect, ErrInput)
			}
			return "", ErrInput
		}
		current, _ := url.Parse(target)
		current.Fragment = ""
		result, err := probeTarget(ctx, current, lookup, dial)
		if err != nil {
			return "", err
		}
		if result == "" {
			return current.String(), nil
		}
		next, err := current.Parse(result)
		if err != nil {
			return "", errors.Join(ErrPreflightRedirect, ErrTarget)
		}
		target = next.String()
	}
	return "", errors.Join(ErrPreflightRedirect, ErrTarget)
}

func probeTarget(ctx context.Context, target *url.URL, lookup lookupIP, dial dialIP) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addresses, err := lookup(ctx, "ip", target.Hostname())
	if err != nil || len(addresses) == 0 {
		return "", ErrPreflightDNS
	}
	for _, address := range addresses {
		if !publicAddress(address.Unmap()) {
			return "", ErrInput
		}
	}

	// Use the validated addresses directly and keep the hostname for HTTP and TLS.
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			failure := ErrPreflightConnection
			for _, ip := range addresses {
				conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				if preflightTimedOut(err) {
					failure = errors.Join(ErrPreflightTimeout, ErrPreflightConnection)
				}
			}
			return nil, failure
		},
	}
	defer transport.CloseIdleConnections()
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	request := func(method string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, target.String(), nil)
		if err != nil {
			return nil, ErrInput
		}
		reply, err := client.Do(req)
		if err != nil {
			return nil, preflightRequestError(err)
		}
		return reply, nil
	}
	reply, err := request(http.MethodHead)
	if err != nil {
		return "", err
	}
	// Карьерный сайт Сбера отвечает 500 на HEAD даже при доступной странице.
	if reply.StatusCode == http.StatusInternalServerError && strings.EqualFold(target.Hostname(), "rabota.sber.ru") {
		reply.Body.Close()
		reply, err = request(http.MethodGet)
		if err != nil {
			return "", err
		}
	}
	defer reply.Body.Close()
	status := reply.StatusCode
	if status >= 300 && status < 400 {
		if location := reply.Header.Get("Location"); location != "" {
			return location, nil
		}
		return "", errors.Join(ErrPreflightRedirect, ErrTarget)
	}
	if status == http.StatusMethodNotAllowed || (status >= 200 && status < 300) {
		return "", nil
	}
	return "", &PreflightHTTPError{Status: status}
}

func preflightTimedOut(err error) bool {
	var networkError net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout())
}

func preflightRequestError(err error) error {
	var verification *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var unknownAuthority x509.UnknownAuthorityError
	switch {
	case errors.Is(err, ErrPreflightTimeout):
		return errors.Join(ErrPreflightTimeout, ErrPreflightConnection)
	case preflightTimedOut(err):
		return ErrPreflightTimeout
	case errors.Is(err, ErrPreflightConnection):
		return ErrPreflightConnection
	case errors.As(err, &verification), errors.As(err, &record), errors.As(err, &unknownAuthority):
		return ErrPreflightTLS
	default:
		return ErrNetwork
	}
}

func publicAddress(address netip.Addr) bool {
	if !address.IsGlobalUnicast() || address.IsPrivate() ||
		(address.Is6() && !globalIPv6.Contains(address)) {
		return false
	}
	for _, prefix := range excludedNetworks {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}
