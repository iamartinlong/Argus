package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/iamartinlong/Argus/internal/domain"
)

// ---------- 渲染 ----------

func TestCertificatesMarkdownEmpty(t *testing.T) {
	if got := certificatesMarkdown(nil); !strings.Contains(got, "无证书") {
		t.Fatalf("空清单应给出提示，got %q", got)
	}
}

func TestCertificatesMarkdownSortedAscending(t *testing.T) {
	now := time.Now().UTC()
	certs := []*domain.Certificate{
		{PrimaryDomain: "later.example.com", Status: domain.StatusValid, NotAfter: now.Add(60 * 24 * time.Hour), AutoRenew: true},
		{PrimaryDomain: "sooner.example.com", Status: domain.StatusExpiring, NotAfter: now.Add(5 * 24 * time.Hour), AutoRenew: false},
	}
	md := certificatesMarkdown(certs)
	// 表头存在
	if !strings.Contains(md, "| 域名 | 状态 | 渠道 | 到期日 | 剩余天数 | 自动续期 |") {
		t.Fatalf("缺少表头: %s", md)
	}
	// 剩余天数升序：sooner 在 later 之前
	if strings.Index(md, "sooner.example.com") > strings.Index(md, "later.example.com") {
		t.Fatalf("应按剩余天数升序: %s", md)
	}
	// 自动续期列区分是/否
	soonerLine := lineContaining(md, "sooner.example.com")
	if !strings.HasSuffix(strings.TrimSpace(soonerLine), "| 否 |") {
		t.Fatalf("auto_renew=false 应显示「否」: %q", soonerLine)
	}
	laterLine := lineContaining(md, "later.example.com")
	if !strings.HasSuffix(strings.TrimSpace(laterLine), "| 是 |") {
		t.Fatalf("auto_renew=true 应显示「是」: %q", laterLine)
	}
}

func TestCertificateMarkdownDetail(t *testing.T) {
	c := &domain.Certificate{
		ID: "c1", PrimaryDomain: "a.example.com", Domains: []string{"a.example.com", "www.a.example.com"},
		Status: domain.StatusValid, Provider: "acme", Verification: domain.VerifyDNS01,
		IssuerCA: "Let's Encrypt", AutoRenew: false,
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
	}
	md := certificateMarkdown(c)
	for _, want := range []string{"a.example.com", "www.a.example.com", "acme", "dns01", "自动续期: false"} {
		if !strings.Contains(md, want) {
			t.Errorf("详情缺少 %q:\n%s", want, md)
		}
	}
	// 不能泄露私钥/证书 PEM
	if strings.Contains(md, "BEGIN") {
		t.Error("详情不应包含 PEM 内容")
	}
}

func TestDomainsMarkdownOrdering(t *testing.T) {
	days := 3
	ds := []DomainBrief{
		{Name: "ok.example.com", Coverage: "covered", CertCount: 1},
		{Name: "miss.example.com", ExpectedStatus: "must_have_cert", Coverage: "missing"},
		{Name: "near.example.com", Coverage: "expiring", DaysToExpire: &days, CertCount: 1},
	}
	md := domainsMarkdown(ds)
	if !strings.Contains(md, "| 域名 | 期望状态 | 覆盖状态 | 剩余天数 | 关联证书数 |") {
		t.Fatalf("缺少表头: %s", md)
	}
	// missing 应排在最前，covered 最后
	if !(strings.Index(md, "miss.example.com") < strings.Index(md, "near.example.com") &&
		strings.Index(md, "near.example.com") < strings.Index(md, "ok.example.com")) {
		t.Fatalf("排序不符（missing → expiring → covered）: %s", md)
	}
	if !strings.Contains(md, "| near.example.com |  | expiring | 3 | 1 |") {
		t.Fatalf("剩余天数渲染不符: %s", md)
	}
}

func TestDomainsMarkdownEmpty(t *testing.T) {
	if got := domainsMarkdown(nil); !strings.Contains(got, "台账为空") {
		t.Fatalf("空台账应给出提示，got %q", got)
	}
}

// ---------- 提示参数 ----------

func TestParseWithinDays(t *testing.T) {
	cases := map[string]int{
		"":     30,
		"15":   15,
		"7":    7,
		"0":    30,
		"-5":   30,
		"abc":  30,
		" 60 ": 60,
	}
	for in, want := range cases {
		if got := parseWithinDays(in, 30); got != want {
			t.Errorf("parseWithinDays(%q) = %d, want %d", in, got, want)
		}
	}
}

func lineContaining(s, sub string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, sub) {
			return line
		}
	}
	return ""
}
