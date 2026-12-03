package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/iamartinlong/Argus/internal/domain"
)

// T16：关闭自动续期后，调度器不续期，但**仍要发到期提醒**。
// 与"导入证书"同款的坑：跳过续期时若提前 continue，提醒就永远发不出去。
func TestScanSkipsRenewWhenAutoRenewOffButStillNotifies(t *testing.T) {
	expiring := &domain.Certificate{
		ID: "cert-off", PrimaryDomain: "off.example.com",
		Status: domain.StatusValid, NotAfter: time.Now().Add(7 * 24 * time.Hour),
	}
	sched, ops, notifier, rules := newTestScheduler([]*domain.Certificate{expiring})
	expiring.AutoRenew = false // newTestScheduler 默认置 true，这里显式关闭
	// 7 天剩余对应 7 天档位（提醒按"最紧适用档位"匹配规则天数）
	seedRule(t, rules, domain.EventCertExpiring, []int{7})

	summary, err := sched.RunScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.renewed) != 0 {
		t.Fatalf("关闭自动续期后不应续期，got %v", ops.renewed)
	}
	if len(notifier.sent) == 0 {
		t.Fatal("关闭自动续期后仍应发到期提醒，got 0")
	}
	found := false
	for _, m := range notifier.sent {
		if strings.Contains(m.Body, "off.example.com") || strings.Contains(m.Title, "off.example.com") {
			found = true
			continue
		}
		for _, v := range m.Details {
			if strings.Contains(v, "off.example.com") {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatalf("提醒消息未包含目标域名: %+v", notifier.sent)
	}
	// 汇总里应记录跳过原因，便于排障
	if !strings.Contains(summary, "auto_renew_off") {
		t.Fatalf("scan summary 应记录 auto_renew_off: %s", summary)
	}
}

// 开启自动续期（默认）时行为不变
func TestScanRenewsWhenAutoRenewOn(t *testing.T) {
	expiring := &domain.Certificate{
		ID: "cert-on", PrimaryDomain: "on.example.com",
		Status: domain.StatusValid, NotAfter: time.Now().Add(10 * 24 * time.Hour),
	}
	sched, ops, _, _ := newTestScheduler([]*domain.Certificate{expiring})

	if _, err := sched.RunScan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(ops.renewed) != 1 || ops.renewed[0] != "cert-on" {
		t.Fatalf("开启自动续期时应续期，got %v", ops.renewed)
	}
}

// SetAutoRenew：导入证书应拒绝（无签发渠道，设置无意义）
func TestSetAutoRenewRejectsImported(t *testing.T) {
	svc, store, _, _ := newTestCertService(newFakeProvider("acme"))
	store.certs["c-import"] = &domain.Certificate{
		ID: "c-import", PrimaryDomain: "imp.example.com", Provider: "import",
		Status: domain.StatusValid, NotAfter: time.Now().Add(90 * 24 * time.Hour),
	}
	if _, err := svc.SetAutoRenew(context.Background(), "c-import", false); err == nil {
		t.Fatal("导入证书不应允许设置自动续期")
	}
}

// SetAutoRenew：正常证书可关闭并落库 + 写审计
func TestSetAutoRenewTogglesAndAudits(t *testing.T) {
	svc, store, _, _ := newTestCertService(newFakeProvider("acme"))
	store.certs["c1"] = &domain.Certificate{
		ID: "c1", PrimaryDomain: "a.example.com", Provider: "acme",
		Status: domain.StatusValid, NotAfter: time.Now().Add(90 * 24 * time.Hour), AutoRenew: true,
	}
	cert, err := svc.SetAutoRenew(context.Background(), "c1", false)
	if err != nil {
		t.Fatal(err)
	}
	if cert.AutoRenew {
		t.Fatal("应已关闭")
	}
	if store.certs["c1"].AutoRenew {
		t.Fatal("应落库")
	}
	if aud, ok := svc.audit.(*fakeAuditStore); ok {
		found := false
		for _, l := range aud.logs {
			if l.Action == domain.AuditCertAutoRenew && strings.Contains(l.Detail, "auto_renew=off") {
				found = true
			}
		}
		if !found {
			t.Fatalf("缺少自动续期审计: %+v", aud.logs)
		}
	}
	cert, err = svc.SetAutoRenew(context.Background(), "c1", true)
	if err != nil {
		t.Fatal(err)
	}
	if !cert.AutoRenew {
		t.Fatal("应已开启")
	}
}
