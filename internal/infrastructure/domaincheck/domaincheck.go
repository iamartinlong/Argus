// Package domaincheck 从 Argus 服务端探测证书域名的 HTTPS 可用性：
// TLS 是否可信、证书是否匹配域名、是否按 canonical 域名完成跳转。
package domaincheck

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxDomains 限制单次探测的域名数，避免一个多 SAN 证书拖住请求。
const maxDomains = 10

// Check 是单个域名的探测结果（JSON 字段供前端直接使用）。
type Check struct {
	Domain      string `json:"domain"`
	URL         string `json:"url"`
	OK          bool   `json:"ok"`
	Status      int    `json:"status"`
	FinalURL    string `json:"final_url"`
	TLSValid    bool   `json:"tls_valid"`
	CertMatches bool   `json:"cert_matches"`
	NotAfter    string `json:"not_after,omitempty"`
	RedirectOK  bool   `json:"redirect_ok"`
	Error       string `json:"error,omitempty"`
}

// Option 调整探测行为。
type Option func(*config)

type config struct {
	client *http.Client
}

// WithHTTPClient 注入客户端（测试用；需能信任目标证书）。
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *config) { cfg.client = c }
}

// Verify 依次探测 domains，canonical 为期望跳转到的目标域名（空则用第一个）。
// 仅允许 https，超时 8 秒/域名；私网域名也可探测（该操作由管理员显式触发）。
func Verify(ctx context.Context, domains []string, canonical string, opts ...Option) []Check {
	cfg := &config{}
	for _, opt := range opts {
		opt(cfg)
	}
	list := uniqueDomains(domains, maxDomains)
	if len(list) == 0 {
		return []Check{}
	}
	if canonical == "" {
		canonical = list[0]
	}
	out := make([]Check, 0, len(list))
	for _, d := range list {
		out = append(out, checkOne(ctx, cfg.client, d, canonical))
	}
	return out
}

func checkOne(ctx context.Context, injected *http.Client, domain, canonical string) Check {
	res := Check{Domain: domain, URL: "https://" + domain + "/"}
	client := injected
	if client == nil {
		client = &http.Client{
			Timeout: 8 * time.Second,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Argus-domaincheck/1.0")
	resp, err := client.Do(req)
	if err != nil {
		res.Error = cleanErr(err)
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))

	res.Status = resp.StatusCode
	res.FinalURL = resp.Request.URL.String()
	res.TLSValid = true
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		leaf := resp.TLS.PeerCertificates[0]
		res.CertMatches = leaf.VerifyHostname(domain) == nil
		res.NotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
	}
	// 跳转目标：所有域名最终都必须落在 canonical 的 https 地址
	final, uerr := url.Parse(res.FinalURL)
	if uerr == nil {
		res.RedirectOK = redirectOK(final, canonical)
		if !res.RedirectOK && final.Scheme != "https" {
			res.Error = "最终跳转不是 HTTPS"
		}
	}
	res.OK = res.TLSValid && res.CertMatches && res.RedirectOK && res.Status > 0 && res.Status < 400
	if !res.OK && res.Error == "" {
		switch {
		case !res.TLSValid:
			res.Error = "TLS 校验失败"
		case !res.CertMatches:
			res.Error = "证书与域名不匹配"
		case !res.RedirectOK:
			res.Error = "未跳转到 " + canonical
		case res.Status >= 400:
			res.Error = fmt.Sprintf("HTTP %d", res.Status)
		}
	}
	return res
}

func redirectOK(final *url.URL, canonical string) bool {
	if final == nil || final.Scheme != "https" {
		return false
	}
	return strings.EqualFold(final.Hostname(), canonical)
}

// uniqueDomains 去重保序，并限制数量。
func uniqueDomains(domains []string, limit int) []string {
	out := make([]string, 0, len(domains))
	seen := map[string]bool{}
	for _, d := range domains {
		d = strings.TrimSpace(strings.ToLower(d))
		if d == "" || seen[d] || strings.Contains(d, "*") {
			continue
		}
		seen[d] = true
		out = append(out, d)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// cleanErr 压缩 tls/x509 错误里冗长的证书细节，保留可读根因。
func cleanErr(err error) string {
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	return msg
}
