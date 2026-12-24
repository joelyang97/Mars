package ledger

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	ecbDailyURL    = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"
	fxMaxBodyBytes = 2 << 20
	fxMaxRedirects = 3
	fxFetchTimeout = 10 * time.Second
)

var assetFXCurrencies = []string{"USD", "EUR", "JPY", "HKD"}

var errFXBlockedAddr = errors.New("fx: 目标地址不允许访问")

var fxBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

func checkFXIPAllowed(ip net.IP) error {
	if ip == nil {
		return errFXBlockedAddr
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return errFXBlockedAddr
	}
	addr = addr.Unmap()
	for _, prefix := range fxBlockedPrefixes {
		if prefix.Contains(addr) {
			return errFXBlockedAddr
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return errFXBlockedAddr
	}
	return nil
}

func newFXHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = fxFetchTimeout
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, errFXBlockedAddr
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				dialer := &net.Dialer{Timeout: timeout}
				var lastErr error
				for _, ipAddr := range ips {
					if err := checkFXIPAllowed(ipAddr.IP); err != nil {
						lastErr = err
						continue
					}
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
					if err == nil {
						return conn, nil
					}
					lastErr = err
				}
				if lastErr == nil {
					return nil, errFXBlockedAddr
				}
				return nil, lastErr
			},
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > fxMaxRedirects {
				return errFXBlockedAddr
			}
			if req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return errFXBlockedAddr
			}
			if ip := net.ParseIP(strings.Trim(req.URL.Hostname(), "[]")); ip != nil {
				return checkFXIPAllowed(ip)
			}
			return nil
		},
	}
}

type ecbEnvelope struct {
	Cube struct {
		Days []struct {
			Time  string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube"`
	} `xml:"Cube"`
}

type parsedECBRates struct {
	Date  string
	Rates map[string]string // currency -> CNY per 1 unit
}

// ParseECBDailyXML parses ECB eurofxref-daily.xml and derives CNY per 1 unit of USD/EUR/JPY/HKD.
func ParseECBDailyXML(body []byte) (parsedECBRates, error) {
	var env ecbEnvelope
	if err := xml.NewDecoder(bytes.NewReader(body)).Decode(&env); err != nil {
		return parsedECBRates{}, fmt.Errorf("解析欧洲央行汇率失败: %w", err)
	}
	if len(env.Cube.Days) == 0 {
		return parsedECBRates{}, errors.New("欧洲央行汇率数据为空")
	}
	day := env.Cube.Days[0]
	if !validDay(day.Time) {
		return parsedECBRates{}, errors.New("欧洲央行汇率日期无效")
	}
	raw := make(map[string]*big.Rat)
	for _, r := range day.Rates {
		rat, ok := new(big.Rat).SetString(strings.TrimSpace(r.Rate))
		if ok && rat.Sign() > 0 {
			raw[r.Currency] = rat
		}
	}
	eurToCNY, ok := raw["CNY"]
	if !ok {
		return parsedECBRates{}, errors.New("欧洲央行数据缺少人民币报价")
	}
	out := parsedECBRates{
		Date:  day.Time,
		Rates: make(map[string]string),
	}
	out.Rates["EUR"] = formatRatRate(eurToCNY, 6)
	for _, ccy := range []string{"USD", "JPY", "HKD"} {
		if eurToCcy, exists := raw[ccy]; exists && eurToCcy.Sign() > 0 {
			cross := new(big.Rat).Quo(eurToCNY, eurToCcy)
			out.Rates[ccy] = formatRatRate(cross, 6)
		}
	}
	return out, nil
}

func formatRatRate(r *big.Rat, decimals int) string {
	s := r.FloatString(decimals)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s
}

func fetchECBDailyRates(ctx context.Context) (parsedECBRates, error) {
	client := newFXHTTPClient(fxFetchTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ecbDailyURL, nil)
	if err != nil {
		return parsedECBRates{}, err
	}
	req.Header.Set("User-Agent", "MarsLedgerFX/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return parsedECBRates{}, errors.New("无法连接欧洲央行汇率服务")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return parsedECBRates{}, fmt.Errorf("欧洲央行返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fxMaxBodyBytes+1))
	if err != nil {
		return parsedECBRates{}, errors.New("读取欧洲央行汇率响应失败")
	}
	if len(body) > fxMaxBodyBytes {
		return parsedECBRates{}, errors.New("欧洲央行汇率响应体过大")
	}
	return ParseECBDailyXML(body)
}

func normalizeAssetCurrency(currency string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", cny:
		return cny, nil
	case "USD", "EUR", "JPY", "HKD":
		return strings.ToUpper(strings.TrimSpace(currency)), nil
	default:
		return "", validation("币种须为 CNY、USD、EUR、JPY 或 HKD")
	}
}

func normalizeFXCurrency(currency string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(currency))
	switch c {
	case "USD", "EUR", "JPY", "HKD":
		return c, nil
	default:
		return "", validation("外币须为 USD、EUR、JPY 或 HKD")
	}
}

func effectiveFXRate(r FXRate) (rate, source string) {
	if r.ManualRate != "" {
		return r.ManualRate, "manual"
	}
	if r.AutoRate != "" {
		if r.AutoSource != "" {
			return r.AutoRate, r.AutoSource
		}
		return r.AutoRate, "ecb"
	}
	return "", "none"
}

func daysBetween(earlier, later string) int {
	t1, err1 := time.Parse(time.DateOnly, earlier)
	t2, err2 := time.Parse(time.DateOnly, later)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(t2.Sub(t1).Hours() / 24)
}

// resolveFXForDate finds the latest valid FX rate <= asOfDate for each foreign currency
// and enforces the 7-calendar-day staleness rule.
func resolveFXForDate(rates []FXRate, asOfDate string) map[string]FXRateSummary {
	out := make(map[string]FXRateSummary, len(assetFXCurrencies))
	for _, ccy := range assetFXCurrencies {
		best := FXRateSummary{Currency: ccy, Source: "none", Missing: true}
		for _, r := range rates {
			if r.Currency != ccy || r.RateDate > asOfDate {
				continue
			}
			eff, src := effectiveFXRate(r)
			if eff == "" {
				continue
			}
			if best.Missing || r.RateDate > best.RateDate {
				diff := daysBetween(r.RateDate, asOfDate)
				best = FXRateSummary{
					Currency:      ccy,
					EffectiveRate: eff,
					RateDate:      r.RateDate,
					Source:        src,
					AutoRate:      r.AutoRate,
					ManualRate:    r.ManualRate,
					StaleDays:     diff,
					Expired:       diff > fxMaxStaleDays,
					Missing:       false,
				}
			}
		}
		out[ccy] = best
	}
	return out
}

// convertToCNYMinor converts an amount in minor units of currency to CNY minor units (fen)
// using an exact rational rate (CNY per 1 major unit of currency).
func convertToCNYMinor(currency string, amountMinor int64, rate string) (int64, error) {
	if currency == cny {
		return amountMinor, nil
	}
	if amountMinor == 0 {
		return 0, nil
	}
	ratio, ok := new(big.Rat).SetString(rate)
	if !ok || ratio.Sign() <= 0 {
		return 0, validation("汇率无效")
	}
	sign := int64(1)
	absAmt := amountMinor
	if absAmt < 0 {
		sign = -1
		absAmt = -absAmt
	}
	cents := new(big.Rat).SetInt64(absAmt)
	if currency == "JPY" {
		cents.Mul(cents, big.NewRat(100, 1))
	}
	cents.Mul(cents, ratio)
	converted, err := strconv.ParseInt(cents.FloatString(0), 10, 64)
	if err != nil || converted > maxMinor {
		return 0, amountOutOfRange()
	}
	return sign * converted, nil
}
