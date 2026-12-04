package mcp

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/iamartinlong/Argus/internal/domain"
)

// 资源与提示的作用域：与证书读取同权限。
const scopeResourceRead = domain.ScopeCertRead

// 资源 URI（自定义 scheme，客户端按 MCP 规范透传）
const (
	uriCertificates = "argus://certificates"
	uriExpiring     = "argus://certificates/expiring"
	uriDomains      = "argus://domains"
	uriCertTemplate = "argus://certificates/{id}"
)

// registerResources 注册可读资源（按 scope 收敛）。
//
// 资源的价值：模型可一次性把清单读入上下文，不必反复调工具；
// 内容用 Markdown 表格，便于直接复述与推理。
func (s *Server) registerResources() {
	if !hasScope(s.cfg.Scopes, scopeResourceRead) {
		return
	}

	s.sdk.AddResource(&mcp.Resource{
		URI:         uriCertificates,
		Name:        "证书清单",
		Description: "全部证书的域名、状态、签发渠道、有效期与剩余天数（Markdown 表格）",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		certs, err := s.ops.ListCertificates(ctx, ListFilter{})
		if err != nil {
			return nil, err
		}
		return textResource(uriCertificates, certificatesMarkdown(certs)), nil
	})

	s.sdk.AddResource(&mcp.Resource{
		URI:         uriExpiring,
		Name:        "临期证书",
		Description: "30 天内到期的证书（含已过期），按剩余天数升序",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		certs, err := s.ops.ListCertificates(ctx, ListFilter{ExpiringWithinDays: 30})
		if err != nil {
			return nil, err
		}
		return textResource(uriExpiring, certificatesMarkdown(certs)), nil
	})

	s.sdk.AddResource(&mcp.Resource{
		URI:         uriDomains,
		Name:        "域名台账",
		Description: "登记域名的覆盖状态（已覆盖/临期/已过期/缺少证书/仅关注）与关联证书数",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		domains, err := s.ops.ListDomains(ctx)
		if err != nil {
			return nil, err
		}
		return textResource(uriDomains, domainsMarkdown(domains)), nil
	})

	// 单证书详情模板：argus://certificates/{id}
	s.sdk.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: uriCertTemplate,
		Name:        "证书详情",
		Description: "按证书 ID 读取详情（SAN/状态/渠道/有效期/部署目标）",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		id := strings.TrimPrefix(req.Params.URI, "argus://certificates/")
		if id == "" || strings.Contains(id, "/") {
			return nil, fmt.Errorf("无效的证书 URI: %s", req.Params.URI)
		}
		cert, err := s.ops.GetCertificate(ctx, id, "")
		if err != nil {
			return nil, err
		}
		return textResource(req.Params.URI, certificateMarkdown(cert)), nil
	})
}

// registerPrompts 注册提示模板（按 scope 收敛）。
//
// 提示的价值：把"巡检证书并给建议"这类常见诉求固化成模板，
// 用户不必每次手打一大段指令。
func (s *Server) registerPrompts() {
	if !hasScope(s.cfg.Scopes, scopeResourceRead) {
		return
	}

	s.sdk.AddPrompt(&mcp.Prompt{
		Name:        "cert_health_check",
		Description: "巡检证书健康状况：列出临期/已过期/缺失证书的域名，并给出处置建议",
		Arguments: []*mcp.PromptArgument{
			{Name: "within_days", Description: "临期阈值（天），默认 30", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		days := parseWithinDays(req.Params.Arguments["within_days"], 30)
		text := fmt.Sprintf(`请对 Argus 的证书做一次健康巡检，重点看 %d 天内到期的情况。

步骤建议：
1. 读取资源 argus://certificates/expiring 获取 %d 天内到期（含已过期）的证书；
2. 读取资源 argus://domains 查看域名台账中"缺少证书"（coverage=missing）与"已过期"的条目；
3. 若需要细节，用 get_certificate 按域名或 ID 查询单张证书。

输出要求：
- 按「已过期 / 7 天内 / 8-%d 天 / 缺少证书」分组列清单（域名 + 到期日 + 剩余天数）；
- 对每组给出处置建议（续期 / 重新签发 / 补签 / 人工确认）；
- 不要执行签发、续期、吊销等写操作，只输出巡检结论与建议。`, days, days, days)
		return &mcp.GetPromptResult{
			Description: fmt.Sprintf("证书健康巡检（%d 天窗口）", days),
			Messages: []*mcp.PromptMessage{
				{Role: "user", Content: &mcp.TextContent{Text: text}},
			},
		}, nil
	})

	s.sdk.AddPrompt(&mcp.Prompt{
		Name:        "plan_renewal",
		Description: "制定续期计划：列出需要续期的证书并说明先后顺序与风险",
		Arguments: []*mcp.PromptArgument{
			{Name: "within_days", Description: "计划覆盖的天数窗口，默认 30", Required: false},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		days := parseWithinDays(req.Params.Arguments["within_days"], 30)
		text := fmt.Sprintf(`请为 Argus 中 %d 天内到期的证书制定一份续期计划。

步骤建议：
1. 读取资源 argus://certificates/expiring，筛出剩余天数 <= %d 的证书；
2. 用 get_certificate 确认每张证书的验证方式（http01/dns01）、渠道与绑定部署目标；
3. 注意：校验 auto_renew=false 的证书不会被自动续期，必须纳入人工计划；导入证书（provider=import）无法续期，只能重新签发并导入。

输出要求：
- 按紧急程度排序（剩余天数升序），标注是否已开启自动续期；
- 每项给出动作（等待自动续期 / 手动 renew_certificate / 重新签发）与风险点；
- 不要在未确认的情况下直接执行写操作。`, days, days)
		return &mcp.GetPromptResult{
			Description: fmt.Sprintf("续期计划（%d 天窗口）", days),
			Messages: []*mcp.PromptMessage{
				{Role: "user", Content: &mcp.TextContent{Text: text}},
			},
		}, nil
	})
}

// ---------- 渲染 ----------

func textResource(uri, text string) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:      uri,
			MIMEType: "text/markdown",
			Text:     text,
		}},
	}
}

// certificatesMarkdown 证书清单表格（按剩余天数升序，空清单给出明确提示）
func certificatesMarkdown(certs []*domain.Certificate) string {
	if len(certs) == 0 {
		return "（无证书）\n"
	}
	sorted := append([]*domain.Certificate(nil), certs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].NotAfter.Equal(sorted[j].NotAfter) {
			return sorted[i].PrimaryDomain < sorted[j].PrimaryDomain
		}
		return sorted[i].NotAfter.Before(sorted[j].NotAfter)
	})
	var b strings.Builder
	b.WriteString("| 域名 | 状态 | 渠道 | 到期日 | 剩余天数 | 自动续期 |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	now := time.Now().UTC()
	for _, c := range sorted {
		days := "-"
		expiry := "-"
		if !c.NotAfter.IsZero() {
			days = strconv.FormatInt(int64(c.NotAfter.Sub(now).Hours()/24), 10)
			expiry = c.NotAfter.Format("2006-01-02")
		}
		auto := "是"
		if !c.AutoRenew {
			auto = "否"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
			c.PrimaryDomain, c.Status, c.Provider, expiry, days, auto)
	}
	return b.String()
}

func certificateMarkdown(c *domain.Certificate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 证书 %s\n\n", c.PrimaryDomain)
	fmt.Fprintf(&b, "- ID: %s\n", c.ID)
	fmt.Fprintf(&b, "- SAN: %s\n", strings.Join(c.Domains, ", "))
	fmt.Fprintf(&b, "- 状态: %s\n", c.Status)
	fmt.Fprintf(&b, "- 渠道: %s\n", c.Provider)
	fmt.Fprintf(&b, "- 验证方式: %s\n", c.Verification)
	fmt.Fprintf(&b, "- 签发 CA: %s\n", c.IssuerCA)
	if !c.NotAfter.IsZero() {
		fmt.Fprintf(&b, "- 有效期: %s 至 %s（剩余 %d 天）\n",
			c.NotBefore.Format("2006-01-02"), c.NotAfter.Format("2006-01-02"),
			int64(c.NotAfter.Sub(time.Now().UTC()).Hours()/24))
	}
	fmt.Fprintf(&b, "- 自动续期: %v\n", c.AutoRenew)
	if len(c.DeployTargetIDs) > 0 {
		fmt.Fprintf(&b, "- 部署目标: %s\n", strings.Join(c.DeployTargetIDs, ", "))
	}
	if c.LastError != "" {
		fmt.Fprintf(&b, "- 最近错误: %s\n", c.LastError)
	}
	return b.String()
}

func domainsMarkdown(domains []DomainBrief) string {
	if len(domains) == 0 {
		return "（域名台账为空）\n"
	}
	order := map[string]int{"missing": 0, "expired": 1, "expiring": 2, "covered": 3, "monitor": 4}
	sorted := append([]DomainBrief(nil), domains...)
	sort.SliceStable(sorted, func(i, j int) bool {
		oi, oj := order[sorted[i].Coverage], order[sorted[j].Coverage]
		if oi != oj {
			return oi < oj
		}
		return sorted[i].Name < sorted[j].Name
	})
	var b strings.Builder
	b.WriteString("| 域名 | 期望状态 | 覆盖状态 | 剩余天数 | 关联证书数 |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, d := range sorted {
		days := "-"
		if d.DaysToExpire != nil {
			days = strconv.Itoa(*d.DaysToExpire)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d |\n",
			d.Name, d.ExpectedStatus, d.Coverage, days, d.CertCount)
	}
	return b.String()
}

// parseWithinDays 解析提示参数（非法或缺省时回退默认值）
func parseWithinDays(raw string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return def
	}
	return n
}
