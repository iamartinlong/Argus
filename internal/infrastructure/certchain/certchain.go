// Package certchain 通过证书的 AIA（Authority Information Access）地址补全中间证书。
//
// 背景：阿里云 / 腾讯云等云厂商的签发接口通常只返回叶子证书（证书链只给元数据），
// 桌面浏览器会通过 AIA 自动补链，移动端与 IIS 不会——表现为
// NET::ERR_CERT_AUTHORITY_INVALID。签发/导入时在服务端补一次链即可。
package certchain

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

const (
	// maxDepth 限制向上追链的层数，防异常证书造成无限请求
	maxDepth = 4
	// maxBody 限制 AIA 响应大小（正常中间证书约 1–3 KB）
	maxBody = 1 << 20
)

type config struct {
	client       *http.Client
	allowPrivate bool
}

// Option 调整补链行为。
type Option func(*config)

// WithHTTPClient 注入 HTTP 客户端（测试或需要走代理时使用）。
func WithHTTPClient(c *http.Client) Option {
	return func(cfg *config) { cfg.client = c }
}

// AllowPrivateNetwork 允许访问私网 / 环回地址。
//
// 仅供测试使用。生产环境默认拒绝非公网地址，避免被恶意证书的 AIA 地址
// 利用做 SSRF（探测内网服务）。
func AllowPrivateNetwork() Option {
	return func(cfg *config) { cfg.allowPrivate = true }
}

// Complete 尝试补全证书链，返回补全后的 PEM。
//
// 返回值：
//   - changed=true 表示成功补入了至少一张中间证书，调用方应使用返回的 PEM；
//   - 不需要补全（已有链 / 自签证书 / 无 AIA）时返回原始 PEM 与 false；
//   - err 为尽力而为过程中的错误（网络不可达、AIA 不可用等），调用方可忽略。
//
// 根证书不会被追加（客户端自带信任根，下发根没有意义且增大握手体积）。
func Complete(ctx context.Context, certPEM string, opts ...Option) (string, bool, error) {
	cfg := &config{}
	for _, opt := range opts {
		opt(cfg)
	}

	certs, err := parseChainPEM(certPEM)
	if err != nil {
		return certPEM, false, err
	}
	if len(certs) == 0 {
		return certPEM, false, errors.New("证书 PEM 为空")
	}
	leaf := certs[0]
	// 已有链，或自签证书（无需中间证书）
	if len(certs) >= 2 || isSelfSigned(leaf) {
		return certPEM, false, nil
	}

	client := cfg.client
	if client == nil {
		client = defaultClient(cfg.allowPrivate)
	}

	chain := []*x509.Certificate{leaf}
	seen := map[string]bool{string(leaf.Raw): true}
	var lastErr error
	for depth := 0; depth < maxDepth; depth++ {
		current := chain[len(chain)-1]
		if len(current.IssuingCertificateURL) == 0 {
			break
		}
		issuer, ferr := fetchIssuer(ctx, client, current)
		if ferr != nil {
			lastErr = ferr
			break
		}
		if issuer == nil || seen[string(issuer.Raw)] || isSelfSigned(issuer) {
			break
		}
		seen[string(issuer.Raw)] = true
		chain = append(chain, issuer)
	}

	if len(chain) == 1 {
		return certPEM, false, lastErr
	}
	return encodeChain(chain), true, lastErr
}

// fetchIssuer 依次尝试证书声明的 AIA 地址，返回通过签名校验的直接签发者。
func fetchIssuer(ctx context.Context, client *http.Client, child *x509.Certificate) (*x509.Certificate, error) {
	var lastErr error
	for _, u := range child.IssuingCertificateURL {
		issuer, err := fetchOne(ctx, client, u, child)
		if err != nil {
			lastErr = err
			continue
		}
		if issuer != nil {
			return issuer, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("AIA 未提供可用的签发者证书")
}

func fetchOne(ctx context.Context, client *http.Client, url string, child *x509.Certificate) (*x509.Certificate, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("不支持的 AIA 地址: %s", url)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("AIA 返回 %d: %s", resp.StatusCode, url)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBody {
		return nil, fmt.Errorf("AIA 响应过大: %s", url)
	}
	for _, c := range parseAnyCerts(data) {
		if child.CheckSignatureFrom(c) == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("AIA 返回的证书不是签发者: %s", url)
}

// parseChainPEM 按顺序解析 PEM 中的 CERTIFICATE 块。
func parseChainPEM(certPEM string) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	rest := []byte(certPEM)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("解析证书失败: %w", err)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("未找到 CERTIFICATE 块")
	}
	return out, nil
}

// parseAnyCerts 解析 AIA 响应（可能是 PEM 或 DER）。
func parseAnyCerts(data []byte) []*x509.Certificate {
	var out []*x509.Certificate
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		if c, err := x509.ParseCertificate(block.Bytes); err == nil {
			out = append(out, c)
		}
	}
	if len(out) > 0 {
		return out
	}
	if c, err := x509.ParseCertificate(data); err == nil {
		return []*x509.Certificate{c}
	}
	return nil
}

func encodeChain(certs []*x509.Certificate) string {
	var b strings.Builder
	for _, c := range certs {
		_ = pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return b.String()
}

// isSelfSigned 判断是否自签（根）证书。
func isSelfSigned(c *x509.Certificate) bool {
	if c == nil || string(c.RawSubject) != string(c.RawIssuer) {
		return false
	}
	return c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}

// defaultClient 构造带 SSRF 防护的 HTTP 客户端。
func defaultClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !isPublicIP(ip) {
				return fmt.Errorf("拒绝访问非公网地址 %s", address)
			}
			return nil
		}
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		MaxIdleConns:          4,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("AIA 重定向过多")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("不支持的重定向协议: %s", req.URL.Scheme)
			}
			return nil
		},
	}
}

// isPublicIP 判断是否公网地址（拒绝环回/私网/链路本地/组播/保留段）。
func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		switch {
		case ip4[0] == 0: // 0.0.0.0/8
			return false
		case ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127: // 100.64.0.0/10 CGNAT
			return false
		case ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 0: // 192.0.0.0/24
			return false
		case ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19): // 198.18.0.0/15
			return false
		case ip4[0] >= 240: // 240.0.0.0/4
			return false
		}
	}
	return true
}
