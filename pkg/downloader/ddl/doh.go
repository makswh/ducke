package ddl

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	dohCache   = make(map[string]dohEntry)
	dohCacheMu sync.RWMutex

	// Shared direct HTTP client for DoH lookups to avoid per-lookup transport leaks
	dohHTTPClient = &http.Client{Timeout: 4 * time.Second}

	sharedResilientTransportOnce sync.Once
	sharedResilientTransport     *http.Transport
)

type dohEntry struct {
	ips     []string
	expires time.Time
}

// ResolveHostDoH resolves a hostname using DNS-over-HTTPS (Cloudflare / Google)
// with in-memory caching and fallback to standard system resolver.
func ResolveHostDoH(ctx context.Context, host string) ([]string, error) {
	hostKey := strings.ToLower(strings.TrimSpace(host))
	if hostKey == "" {
		return nil, fmt.Errorf("empty host")
	}

	// 1. Check in-memory cache
	dohCacheMu.RLock()
	if entry, found := dohCache[hostKey]; found && time.Now().Before(entry.expires) {
		dohCacheMu.RUnlock()
		return entry.ips, nil
	}
	dohCacheMu.RUnlock()

	// 2. Try fast system DNS first (1.5s timeout)
	sysCtx, sysCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	ips, err := net.DefaultResolver.LookupHost(sysCtx, hostKey)
	sysCancel()
	if err == nil && len(ips) > 0 {
		cacheIPs(hostKey, ips, 10*time.Minute)
		return ips, nil
	}

	// 3. Fallback to Cloudflare DoH
	if dohIPs, dohErr := queryDoHJSON(ctx,
		"https://cloudflare-dns.com/dns-query?name="+url.QueryEscape(hostKey)+"&type=A",
		"application/dns-json", "Cloudflare"); dohErr == nil && len(dohIPs) > 0 {
		cacheIPs(hostKey, dohIPs, 30*time.Minute)
		return dohIPs, nil
	}

	// 4. Fallback to Google DoH
	if dohIPs, dohErr := queryDoHJSON(ctx,
		"https://dns.google/resolve?name="+url.QueryEscape(hostKey)+"&type=A",
		"", "Google"); dohErr == nil && len(dohIPs) > 0 {
		cacheIPs(hostKey, dohIPs, 30*time.Minute)
		return dohIPs, nil
	}

	if len(ips) > 0 {
		return ips, nil
	}
	return nil, fmt.Errorf("failed to resolve %s via DNS and DoH: %v", hostKey, err)
}

func cacheIPs(host string, ips []string, ttl time.Duration) {
	dohCacheMu.Lock()
	defer dohCacheMu.Unlock()
	dohCache[host] = dohEntry{
		ips:     ips,
		expires: time.Now().Add(ttl),
	}
}

func queryDoHJSON(ctx context.Context, reqURL, acceptHeader, providerName string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	if acceptHeader != "" {
		req.Header.Set("Accept", acceptHeader)
	}

	resp, err := dohHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s DoH returned HTTP %d", providerName, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var res struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}

	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}

	var ips []string
	for _, a := range res.Answer {
		if a.Type == 1 && net.ParseIP(a.Data) != nil {
			ips = append(ips, a.Data)
		}
	}

	if len(ips) == 0 {
		return nil, fmt.Errorf("no A records returned by %s DoH", providerName)
	}
	return ips, nil
}

func getResilientTransport() *http.Transport {
	sharedResilientTransportOnce.Do(func() {
		dialer := &net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		sharedResilientTransport = &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return dialer.DialContext(ctx, network, addr)
				}

				if net.ParseIP(host) != nil {
					return dialer.DialContext(ctx, network, addr)
				}

				ips, err := ResolveHostDoH(ctx, host)
				if err != nil || len(ips) == 0 {
					return dialer.DialContext(ctx, network, addr)
				}

				var lastErr error
				for _, ip := range ips {
					targetAddr := net.JoinHostPort(ip, port)
					ipCtx, ipCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
					conn, dErr := dialer.DialContext(ipCtx, network, targetAddr)
					ipCancel()
					if dErr == nil {
						return conn, nil
					}
					lastErr = dErr
				}
				return nil, lastErr
			},
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}
	})
	return sharedResilientTransport
}

// NewResilientHTTPClient creates an HTTP client backed by the shared DoH-enabled transport,
// avoiding leaking connection pools across resolvers and file streams.
func NewResilientHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: getResilientTransport(),
		Timeout:   timeout,
	}
}
