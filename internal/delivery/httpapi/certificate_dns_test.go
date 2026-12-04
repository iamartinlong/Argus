package httpapi

import (
	"testing"

	"github.com/iamartinlong/Argus/internal/testcert"

	"github.com/iamartinlong/Argus/internal/domain"
)

// T15：明细要显示 DNS 提供商。基础转换必须带出账户 ID 与"手动凭据"标记。
func TestToCertResponseDNSFields(t *testing.T) {
	cert := &domain.Certificate{
		ID:                   "c1",
		PrimaryDomain:        "a.example.com",
		Verification:         domain.VerifyDNS01,
		DNSProviderAccountID: "acc-1",
	}
	r := toCertResponse(cert)
	if r.DNSProviderAccountID != "acc-1" {
		t.Fatalf("账户 ID 未带出: %q", r.DNSProviderAccountID)
	}
	if r.DNSManualConfig {
		t.Fatal("绑定了账户时不应标记为手动凭据")
	}
}

// 旧数据：只有 DNSConfigEnc、没有账户 → 标记为手动凭据
func TestToCertResponseManualDNSConfig(t *testing.T) {
	cert := &domain.Certificate{
		ID:           "c1",
		Verification: domain.VerifyDNS01,
		DNSConfigEnc: "encrypted-blob",
	}
	r := toCertResponse(cert)
	if !r.DNSManualConfig {
		t.Fatal("仅有 DNSConfigEnc 时应标记 dns_manual_config=true")
	}
	if r.DNSProviderAccountID != "" {
		t.Fatalf("不应有账户 ID: %q", r.DNSProviderAccountID)
	}
	// 凭据本身绝不能出现在响应里
	if r.DNSProviderAccountName != "" || r.DNSProvider != "" {
		t.Fatal("不应带出账户名/provider")
	}
}

// 有账户映射时补全名称与 provider
func TestEnrichDNS(t *testing.T) {
	cert := &domain.Certificate{ID: "c1", DNSProviderAccountID: "acc-1"}
	accounts := map[string]*domain.DnsProviderAccount{
		"acc-1": {ID: "acc-1", Name: "生产 Cloudflare", Provider: domain.DnsCloudflare},
	}
	r := toCertResponseWithDNS(cert, accounts)
	if r.DNSProviderAccountName != "生产 Cloudflare" {
		t.Fatalf("账户名未解析: %q", r.DNSProviderAccountName)
	}
	if r.DNSProvider != "cloudflare" {
		t.Fatalf("provider 未解析: %q", r.DNSProvider)
	}
}

// 账户已被删除（ID 存在但映射里没有）→ 只保留 ID，不 panic
func TestEnrichDNSMissingAccount(t *testing.T) {
	cert := &domain.Certificate{ID: "c1", DNSProviderAccountID: "gone"}
	r := toCertResponseWithDNS(cert, map[string]*domain.DnsProviderAccount{})
	if r.DNSProviderAccountID != "gone" {
		t.Fatalf("ID 应保留: %q", r.DNSProviderAccountID)
	}
	if r.DNSProviderAccountName != "" || r.DNSProvider != "" {
		t.Fatal("账户不存在时不应有名称/provider")
	}
}

// accounts 为 nil（查询失败）时降级，不影响主流程
func TestEnrichDNSNilMap(t *testing.T) {
	cert := &domain.Certificate{ID: "c1", DNSProviderAccountID: "acc-1"}
	r := toCertResponseWithDNS(cert, nil)
	if r.DNSProviderAccountID != "acc-1" {
		t.Fatal("ID 应保留")
	}
	if r.DNSProviderAccountName != "" {
		t.Fatal("nil 映射不应解析名称")
	}
}

// 未绑定账户且无手动凭据（如 http01）→ 两者皆空
func TestToCertResponseNoDNS(t *testing.T) {
	cert := &domain.Certificate{ID: "c1", Verification: domain.VerifyHTTP01}
	r := toCertResponse(cert)
	if r.DNSProviderAccountID != "" || r.DNSManualConfig {
		t.Fatalf("http01 不应有 DNS 字段: %+v", r)
	}
}

// 证书链计数：1 = 只有叶子（移动端可能需要中间证书）
func TestCountPEMCerts(t *testing.T) {
	certPEM, _ := genPEMForCount(t)
	if got := countPEMCerts(certPEM); got != 1 {
		t.Fatalf("单证书应计 1，got %d", got)
	}
	if got := countPEMCerts(certPEM + certPEM); got != 2 {
		t.Fatalf("两张应计 2，got %d", got)
	}
	if got := countPEMCerts(""); got != 0 {
		t.Fatalf("空串应计 0，got %d", got)
	}
	if got := countPEMCerts("not a pem"); got != 0 {
		t.Fatalf("非 PEM 应计 0，got %d", got)
	}
	// 无关块不计入
	if got := countPEMCerts("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"); got != 0 {
		t.Fatalf("私钥块不应计入，got %d", got)
	}
}

// genPEMForCount 生成一张自签证书 PEM（仅用于计数测试）
func genPEMForCount(t *testing.T) (string, string) {
	t.Helper()
	c, k, err := testcert.GenTestCert("count.example.com")
	if err != nil {
		t.Fatal(err)
	}
	return c, k
}
