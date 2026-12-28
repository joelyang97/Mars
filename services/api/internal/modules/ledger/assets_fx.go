package ledger

import (
	"bytes"
	"context"
	"encoding/json"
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
	"sync"
	"time"
)

const (
	ecbDailyURL    = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"
	cfetsDailyURL  = "https://www.chinamoney.com.cn/r/cms/www/chinamoney/data/fx/ccpr.json"
	fxMaxBodyBytes = 2 << 20
	fxMaxRedirects = 3
	fxFetchTimeout = 10 * time.Second

	fxSourceCFETS = "cfets"
	fxSourceECB   = "ecb"
)

var fxCrossCheckMaxDeviation = big.NewRat(5, 100) // 5%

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

type cfetsDailyPayload struct {
	Data struct {
		LastDate   string `json:"lastDate"`
		LastDateEn string `json:"lastDateEn"`
	} `json:"data"`
	Records []struct {
		Price        string `json:"price"`
		VrtEName     string `json:"vrtEName"`
		ForeignCName string `json:"foreignCName"`
	} `json:"records"`
}

func parseCFETSDate(lastDate, lastDateEn string) (string, bool) {
	if s := strings.TrimSpace(lastDate); s != "" {
		fields := strings.Fields(s)
		if len(fields) > 0 && validDay(fields[0]) {
			return fields[0], true
		}
	}
	if s := strings.TrimSpace(lastDateEn); s != "" {
		fields := strings.Fields(s)
		if len(fields) > 0 {
			if t, err := time.Parse("02/01/2006", fields[0]); err == nil {
				return t.Format(time.DateOnly), true
			}
		}
	}
	return "", false
}

// ParseCFETSDailyJSON parses ChinaMoney (CFETS) ccpr.json and extracts CNY per 1 unit of USD/EUR/JPY/HKD.
func ParseCFETSDailyJSON(body []byte) (parsedECBRates, error) {
	var payload cfetsDailyPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return parsedECBRates{}, fmt.Errorf("解析中国外汇交易中心汇率失败: %w", err)
	}
	date, ok := parseCFETSDate(payload.Data.LastDate, payload.Data.LastDateEn)
	if !ok {
		return parsedECBRates{}, errors.New("中国外汇交易中心汇率日期无效")
	}
	out := parsedECBRates{
		Date:  date,
		Rates: make(map[string]string),
	}
	hundred := big.NewRat(100, 1)
	for _, rec := range payload.Records {
		pair := strings.ToUpper(strings.TrimSpace(rec.VrtEName))
		var ccy string
		var divideBy100 bool
		switch pair {
		case "USD/CNY":
			ccy = "USD"
		case "EUR/CNY":
			ccy = "EUR"
		case "100JPY/CNY":
			ccy = "JPY"
			divideBy100 = true
		case "HKD/CNY":
			ccy = "HKD"
		default:
			continue
		}
		rat, ok := new(big.Rat).SetString(strings.TrimSpace(rec.Price))
		if !ok || rat.Sign() <= 0 {
			continue
		}
		if divideBy100 {
			rat = new(big.Rat).Quo(rat, hundred)
		}
		out.Rates[ccy] = formatRatRate(rat, 6)
	}
	if len(out.Rates) == 0 {
		return parsedECBRates{}, errors.New("中国外汇交易中心汇率数据为空")
	}
	return out, nil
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

func fetchFXBody(ctx context.Context, rawURL, referer, provider string) ([]byte, error) {
	client := newFXHTTPClient(fxFetchTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MarsLedgerFX/1.0")
	if referer != "" {
		req.Header.Set("Referer", referer)
		req.Header.Set("Accept", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接%s汇率服务", provider)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%s返回 HTTP %d", provider, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fxMaxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取%s汇率响应失败", provider)
	}
	if len(body) > fxMaxBodyBytes {
		return nil, fmt.Errorf("%s汇率响应体过大", provider)
	}
	return body, nil
}

func fetchECBDailyRates(ctx context.Context) (parsedECBRates, error) {
	body, err := fetchFXBody(ctx, ecbDailyURL, "", "欧洲央行")
	if err != nil {
		return parsedECBRates{}, err
	}
	return ParseECBDailyXML(body)
}

func fetchCFETSDailyRates(ctx context.Context) (parsedECBRates, error) {
	body, err := fetchFXBody(ctx, cfetsDailyURL, "https://www.chinamoney.com.cn/", "中国外汇交易中心")
	if err != nil {
		return parsedECBRates{}, err
	}
	return ParseCFETSDailyJSON(body)
}

type resolvedFXItem struct {
	Rate   string
	Source string
}

type resolvedFXBatch struct {
	Date       string
	SourceText string
	Items      map[string]resolvedFXItem
	Rejected   []FXRejectedRate
	Warnings   []string
}

func fxRelativeDeviation(aStr, bStr string) (*big.Rat, bool) {
	a, okA := new(big.Rat).SetString(strings.TrimSpace(aStr))
	b, okB := new(big.Rat).SetString(strings.TrimSpace(bStr))
	if !okA || !okB || a.Sign() <= 0 || b.Sign() <= 0 {
		return nil, false
	}
	diff := new(big.Rat).Sub(a, b)
	if diff.Sign() < 0 {
		diff.Neg(diff)
	}
	base := a
	if b.Cmp(a) < 0 {
		base = b
	}
	return new(big.Rat).Quo(diff, base), true
}

func formatDeviationPct(dev *big.Rat) string {
	pct := new(big.Rat).Mul(dev, big.NewRat(100, 1))
	return pct.FloatString(2) + "%"
}

func batchFromSingleSource(parsed parsedECBRates, source, sourceText string, warnings []string) resolvedFXBatch {
	items := make(map[string]resolvedFXItem, len(assetFXCurrencies))
	for _, ccy := range assetFXCurrencies {
		if rate, ok := parsed.Rates[ccy]; ok {
			items[ccy] = resolvedFXItem{Rate: rate, Source: source}
		}
	}
	return resolvedFXBatch{
		Date:       parsed.Date,
		SourceText: sourceText,
		Items:      items,
		Warnings:   warnings,
	}
}

// resolveDualSourceFX merges CFETS and ECB daily rates:
//   - If only one source succeeded, degrade to that source with a warning.
//   - If both succeeded on different dates (e.g., holiday on one side), pick the newer date.
//   - If both succeeded on the same date, cross-check each currency (max 5% deviation);
//     passing currencies use CFETS as primary, while deviating currencies are rejected (Plan A).
func resolveDualSourceFX(cfets *parsedECBRates, cfetsErr error, ecb *parsedECBRates, ecbErr error) (resolvedFXBatch, error) {
	switch {
	case cfets == nil && ecb == nil:
		return resolvedFXBatch{}, fmt.Errorf("双源获取汇率均失败（中国外汇交易中心：%v；欧洲央行：%v）", cfetsErr, ecbErr)
	case cfets != nil && ecb == nil:
		return batchFromSingleSource(
			*cfets,
			fxSourceCFETS,
			"中国外汇交易中心中间价（欧洲央行暂不可用，已降级单源）",
			[]string{fmt.Sprintf("欧洲央行汇率暂不可用（%v），已降级采用中国外汇交易中心报价", ecbErr)},
		), nil
	case cfets == nil && ecb != nil:
		return batchFromSingleSource(
			*ecb,
			fxSourceECB,
			"欧洲央行参考汇率推算（中国外汇交易中心暂不可用，已降级单源）",
			[]string{fmt.Sprintf("中国外汇交易中心汇率暂不可用（%v），已降级采用欧洲央行报价", cfetsErr)},
		), nil
	}

	if cfets.Date > ecb.Date {
		return batchFromSingleSource(*cfets, fxSourceCFETS, "中国外汇交易中心中间价", nil), nil
	}
	if ecb.Date > cfets.Date {
		return batchFromSingleSource(*ecb, fxSourceECB, "欧洲央行参考汇率推算", nil), nil
	}

	// Same date on both sources: cross-check per currency, CFETS as primary, reject >5% deviation.
	batch := resolvedFXBatch{
		Date:       cfets.Date,
		SourceText: "中国外汇交易中心中间价（已与欧洲央行交叉校验）",
		Items:      make(map[string]resolvedFXItem, len(assetFXCurrencies)),
	}
	for _, ccy := range assetFXCurrencies {
		cRate, hasCFETS := cfets.Rates[ccy]
		eRate, hasECB := ecb.Rates[ccy]
		switch {
		case hasCFETS && hasECB:
			dev, ok := fxRelativeDeviation(cRate, eRate)
			if !ok {
				reason := fmt.Sprintf("%s 同日双源报价格式异常（CFETS=%s，ECB=%s），已拒绝自动入库", ccy, cRate, eRate)
				batch.Rejected = append(batch.Rejected, FXRejectedRate{
					Currency:    ccy,
					RateDate:    cfets.Date,
					PrimaryRate: cRate,
					BackupRate:  eRate,
					Reason:      reason,
				})
				batch.Warnings = append(batch.Warnings, reason)
				continue
			}
			if dev.Cmp(fxCrossCheckMaxDeviation) > 0 {
				devPct := formatDeviationPct(dev)
				reason := fmt.Sprintf("%s 同日双源偏差 %s 超过 5%% 阈值（CFETS=%s，ECB=%s），已拒绝自动入库，请核对或手动录入", ccy, devPct, cRate, eRate)
				batch.Rejected = append(batch.Rejected, FXRejectedRate{
					Currency:     ccy,
					RateDate:     cfets.Date,
					PrimaryRate:  cRate,
					BackupRate:   eRate,
					DeviationPct: devPct,
					Reason:       reason,
				})
				batch.Warnings = append(batch.Warnings, reason)
				continue
			}
			batch.Items[ccy] = resolvedFXItem{Rate: cRate, Source: fxSourceCFETS}
		case hasCFETS:
			batch.Items[ccy] = resolvedFXItem{Rate: cRate, Source: fxSourceCFETS}
			batch.Warnings = append(batch.Warnings, fmt.Sprintf("%s 缺少欧洲央行同日对照报价，已采用中国外汇交易中心报价", ccy))
		case hasECB:
			batch.Items[ccy] = resolvedFXItem{Rate: eRate, Source: fxSourceECB}
			batch.Warnings = append(batch.Warnings, fmt.Sprintf("%s 缺少中国外汇交易中心同日报价，已采用欧洲央行报价", ccy))
		}
	}
	if len(batch.Rejected) > 0 {
		batch.SourceText = "中国外汇交易中心中间价（交叉校验发现异常币种）"
	}
	return batch, nil
}

func fetchDualSourceFXRates(ctx context.Context) (resolvedFXBatch, error) {
	var (
		cfetsRes parsedECBRates
		cfetsErr error
		ecbRes   parsedECBRates
		ecbErr   error
		wg       sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		cfetsRes, cfetsErr = fetchCFETSDailyRates(ctx)
	}()
	go func() {
		defer wg.Done()
		ecbRes, ecbErr = fetchECBDailyRates(ctx)
	}()
	wg.Wait()

	var cfetsPtr, ecbPtr *parsedECBRates
	if cfetsErr == nil {
		cfetsPtr = &cfetsRes
	}
	if ecbErr == nil {
		ecbPtr = &ecbRes
	}
	return resolveDualSourceFX(cfetsPtr, cfetsErr, ecbPtr, ecbErr)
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
