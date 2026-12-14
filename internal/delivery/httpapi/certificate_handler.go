package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iamartinlong/Argus/internal/application"
	"github.com/iamartinlong/Argus/internal/domain"
	"github.com/iamartinlong/Argus/internal/infrastructure/certbundle"
	"github.com/iamartinlong/Argus/internal/infrastructure/domaincheck"
)

type certResponse struct {
	ID              string   `json:"id"`
	Domains         []string `json:"domains"`
	PrimaryDomain   string   `json:"primary_domain"`
	Provider        string   `json:"provider"`
	Status          string   `json:"status"`
	IssuerCA        string   `json:"issuer_ca"`
	NotBefore       string   `json:"not_before"`
	NotAfter        string   `json:"not_after"`
	Verification    string   `json:"verification"`
	DeployTargetIDs []string `json:"deploy_target_ids"`
	NotifyEvents    []string `json:"notify_events"`
	ContactName     string   `json:"contact_name"`
	ContactEmail    string   `json:"contact_email"`
	ContactPhone    string   `json:"contact_phone"`
	DomainID        string   `json:"domain_id"`
	DomainName      string   `json:"domain_name"`
	LastError       string   `json:"last_error"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
	DaysToExpire    int64    `json:"days_to_expire"`
	AutoRenew       bool     `json:"auto_renew"` // 是否参与调度器自动续期（关闭后仍收到期提醒）
	// DNS-01 验证凭据来源（明细展示用；凭据本身永不返回）
	DNSProviderAccountID   string `json:"dns_provider_account_id"`   // 绑定的 DNS 验证账户 ID（空=未用账户）
	DNSProviderAccountName string `json:"dns_provider_account_name"` // 账户名称（账户已删则为空）
	DNSProvider            string `json:"dns_provider"`              // alidns/cloudflare/dnspod/godaddy
	DNSManualConfig        bool   `json:"dns_manual_config"`         // true=未绑账户但签发时手动填了凭据
	// ChainCount 证书链中的证书数量（1 = 只有叶子证书，通常缺少中间证书）
	ChainCount int `json:"chain_count"`
}

func toCertResponse(c *domain.Certificate) certResponse {
	days := int64(0)
	if !c.NotAfter.IsZero() {
		days = int64(time.Until(c.NotAfter).Hours() / 24)
	}
	return certResponse{
		ID:              c.ID,
		Domains:         c.Domains,
		PrimaryDomain:   c.PrimaryDomain,
		Provider:        c.Provider,
		Status:          string(c.Status),
		IssuerCA:        c.IssuerCA,
		NotBefore:       formatTime(c.NotBefore),
		NotAfter:        formatTime(c.NotAfter),
		Verification:    string(c.Verification),
		DeployTargetIDs: nonNilStrings(c.DeployTargetIDs),
		NotifyEvents:    notifyEventStrings(c.NotifyEvents),
		ContactName:     c.ContactName,
		ContactEmail:    c.ContactEmail,
		ContactPhone:    c.ContactPhone,
		DomainID:        c.DomainID,
		DomainName:      c.DomainName,
		LastError:       c.LastError,
		CreatedAt:       c.CreatedAt.Format(time.RFC3339),
		UpdatedAt:       c.UpdatedAt.Format(time.RFC3339),
		DaysToExpire:    days,
		AutoRenew:       c.AutoRenew,
		// DNS 凭据来源：账户 ID 直接来自证书；账户名/provider 需另查（见 enrichDNS）
		DNSProviderAccountID: c.DNSProviderAccountID,
		DNSManualConfig:      c.DNSProviderAccountID == "" && c.DNSConfigEnc != "",
		ChainCount:           countPEMCerts(c.CertificatePEM),
	}
}

// enrichDNS 用 id→账户 映射补全 DNS 账户的名称与 provider。
// accounts 为 nil 时不做解析（仅保留 ID 与手动凭据标记）。
func enrichDNS(resp certResponse, c *domain.Certificate, accounts map[string]*domain.DnsProviderAccount) certResponse {
	if c.DNSProviderAccountID == "" || accounts == nil {
		return resp
	}
	if acc, ok := accounts[c.DNSProviderAccountID]; ok {
		resp.DNSProviderAccountName = acc.Name
		resp.DNSProvider = string(acc.Provider)
	}
	return resp
}

// toCertResponseWithDNS 基础转换 + DNS 账户解析
func toCertResponseWithDNS(c *domain.Certificate, accounts map[string]*domain.DnsProviderAccount) certResponse {
	return enrichDNS(toCertResponse(c), c, accounts)
}

// notifyEventStrings 通知事件转字符串切片；nil → 空切片
func notifyEventStrings(events []domain.NotificationEvent) []string {
	if events == nil {
		return []string{}
	}
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, string(e))
	}
	return out
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type orderResponse struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	Attempts   int    `json:"attempts"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
}

func toOrderResponse(o *domain.Order) orderResponse {
	out := orderResponse{
		ID:        o.ID,
		Type:      string(o.Type),
		Status:    string(o.Status),
		Error:     o.Error,
		Attempts:  o.Attempts,
		StartedAt: o.StartedAt.Format(time.RFC3339),
	}
	if o.FinishedAt != nil {
		out.FinishedAt = o.FinishedAt.Format(time.RFC3339)
	}
	return out
}

type issueRequest struct {
	Domains              []string          `json:"domains"`
	AccountID            string            `json:"account_id"`
	ContactID            string            `json:"contact_id"`
	Verification         string            `json:"verification"`
	DNSConfig            map[string]string `json:"dns_config"`
	DNSProviderAccountID string            `json:"dns_provider_account_id"`
	DeployTargetIDs      []string          `json:"deploy_target_ids"`
	CSRPEM               string            `json:"csr_pem"`
	NotifyEvents         []string          `json:"notify_events"`
}

type importRequest struct {
	Domains         []string `json:"domains"`
	Certificate     string   `json:"certificate"`
	PrivateKey      string   `json:"private_key"`
	Verification    string   `json:"verification"`
	DeployTargetIDs []string `json:"deploy_target_ids"`
	PFX             string   `json:"pfx"`          // base64 编码的 PKCS#12 文件内容
	PFXPassword     string   `json:"pfx_password"` // PFX 密码
	NotifyEvents    []string `json:"notify_events"`
}

// notifyEventsFromStrings 字符串切片转通知事件切片
func notifyEventsFromStrings(in []string) []domain.NotificationEvent {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.NotificationEvent, 0, len(in))
	for _, s := range in {
		out = append(out, domain.NotificationEvent(s))
	}
	return out
}

type CertificateHandler struct {
	certs       *application.CertificateService
	deploy      *application.DeployService
	dnsAccounts *application.DnsProviderAccountService
	cryptor     application.Cryptor
	audit       domain.AuditStore
}

func newCertificateHandler(certs *application.CertificateService, deploy *application.DeployService, dnsAccounts *application.DnsProviderAccountService, cryptor application.Cryptor, audit domain.AuditStore) *CertificateHandler {
	return &CertificateHandler{certs: certs, deploy: deploy, dnsAccounts: dnsAccounts, cryptor: cryptor, audit: audit}
}

// dnsAccountsMap 一次性拉取 DNS 账户并建 id→账户 映射（避免逐证书查询）。
// 出错时返回 nil：明细退化为只显示账户 ID，不影响主流程。
func (h *CertificateHandler) dnsAccountsMap(ctx context.Context) map[string]*domain.DnsProviderAccount {
	if h.dnsAccounts == nil {
		return nil
	}
	list, err := h.dnsAccounts.List(ctx)
	if err != nil {
		return nil
	}
	m := make(map[string]*domain.DnsProviderAccount, len(list))
	for _, a := range list {
		m[a.ID] = a
	}
	return m
}

func (h *CertificateHandler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/", h.list)
	r.Get("/{id}", h.get)
	r.Get("/{id}/orders", h.orders)
	r.Get("/{id}/deploy-records", h.deployRecords)
	r.Get("/{id}/download", h.download)
	// 写操作：仅 admin/operator
	r.Group(func(r chi.Router) {
		r.Use(requireRole(domain.RoleAdmin, domain.RoleOperator))
		r.Post("/", h.issue)
		r.Post("/import", h.importCert)
		r.Post("/batch-renew", h.batchRenew)
		r.Post("/batch-deploy", h.batchDeploy)
		r.Post("/{id}/renew", h.renew)
		r.Post("/{id}/revoke", h.revoke)
		r.Put("/{id}/targets", h.updateTargets)
		r.Put("/{id}/notify-events", h.updateNotifyEvents)
		r.Put("/{id}/auto-renew", h.updateAutoRenew)
		r.Post("/{id}/deploy", h.deployCert)
		r.Post("/{id}/verify-domains", h.verifyDomains)
		r.Delete("/{id}", h.delete)
	})
	return r
}

type batchRequest struct {
	IDs      []string `json:"ids"`
	TargetID string   `json:"target_id"`
}

type batchFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type batchResult struct {
	Success int            `json:"success"`
	Failed  []batchFailure `json:"failed"`
}

const maxBatchSize = 20

// dedupIDs 去重并保持顺序
func dedupIDs(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (h *CertificateHandler) batchRenew(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if !readJSON(w, r, &req) {
		return
	}
	ids := dedupIDs(req.IDs)
	if len(ids) == 0 {
		writeError(w, r, http.StatusBadRequest, "请选择至少一个证书")
		return
	}
	if len(ids) > maxBatchSize {
		writeError(w, r, http.StatusBadRequest, "单次批量操作最多 20 个证书")
		return
	}
	result := batchResult{Failed: []batchFailure{}}
	for _, id := range ids {
		if _, err := h.certs.Renew(r.Context(), id, nil, ""); err != nil {
			result.Failed = append(result.Failed, batchFailure{ID: id, Error: err.Error()})
			continue
		}
		result.Success++
	}
	writeOK(w, r, result)
}

func (h *CertificateHandler) batchDeploy(w http.ResponseWriter, r *http.Request) {
	var req batchRequest
	if !readJSON(w, r, &req) {
		return
	}
	ids := dedupIDs(req.IDs)
	if len(ids) == 0 {
		writeError(w, r, http.StatusBadRequest, "请选择至少一个证书")
		return
	}
	if len(ids) > maxBatchSize {
		writeError(w, r, http.StatusBadRequest, "单次批量操作最多 20 个证书")
		return
	}
	if req.TargetID == "" {
		writeError(w, r, http.StatusBadRequest, "请指定部署目标")
		return
	}
	// 校验目标存在
	targets, err := h.deploy.ListTargets(r.Context())
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	targetOK := false
	for _, t := range targets {
		if t.ID == req.TargetID {
			targetOK = true
			break
		}
	}
	if !targetOK {
		writeError(w, r, http.StatusNotFound, "部署目标不存在")
		return
	}
	result := batchResult{Failed: []batchFailure{}}
	for _, id := range ids {
		if err := h.deploy.DeployToTargets(r.Context(), id, []string{req.TargetID}); err != nil {
			result.Failed = append(result.Failed, batchFailure{ID: id, Error: err.Error()})
			continue
		}
		result.Success++
	}
	writeOK(w, r, result)
}

type deployRequest struct {
	TargetIDs []string `json:"target_ids"`
}

// updateTargets 更新证书的部署目标绑定（签发后可随时增删改）
func (h *CertificateHandler) updateTargets(w http.ResponseWriter, r *http.Request) {
	var req issueRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.certs.UpdateTargets(r.Context(), chi.URLParam(r, "id"), req.DeployTargetIDs); err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	cert, err := h.certs.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

// updateNotifyEvents 更新证书的通知事件订阅（签发后可随时调整）
func (h *CertificateHandler) updateNotifyEvents(w http.ResponseWriter, r *http.Request) {
	var req issueRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	cert, err := h.certs.UpdateNotifyEvents(r.Context(), chi.URLParam(r, "id"), notifyEventsFromStrings(req.NotifyEvents))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

// updateAutoRenew 开关证书的自动续期（T16）。关闭后不再自动续期，但仍发到期提醒。
func (h *CertificateHandler) updateAutoRenew(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	cert, err := h.certs.SetAutoRenew(r.Context(), chi.URLParam(r, "id"), req.Enabled)
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

func (h *CertificateHandler) deployCert(w http.ResponseWriter, r *http.Request) {
	var req deployRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	// 未指定目标时部署证书绑定的全部目标
	if len(req.TargetIDs) == 0 {
		cert, err := h.certs.Get(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			writeError(w, r, mapError(err), err.Error())
			return
		}
		req.TargetIDs = cert.DeployTargetIDs
	}
	if len(req.TargetIDs) == 0 {
		writeError(w, r, http.StatusBadRequest, "该证书未绑定部署目标")
		return
	}
	if err := h.deploy.DeployToTargets(r.Context(), chi.URLParam(r, "id"), req.TargetIDs); err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, map[string]bool{"ok": true})
}

func (h *CertificateHandler) deployRecords(w http.ResponseWriter, r *http.Request) {
	records, err := h.deploy.Records(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	out := make([]recordResponse, 0, len(records))
	for _, rec := range records {
		out = append(out, toRecordResponse(rec))
	}
	writeOK(w, r, out)
}

func (h *CertificateHandler) list(w http.ResponseWriter, r *http.Request) {
	certs, err := h.certs.List(r.Context())
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	accounts := h.dnsAccountsMap(r.Context())
	out := make([]certResponse, 0, len(certs))
	for _, c := range certs {
		out = append(out, toCertResponseWithDNS(c, accounts))
	}
	writeOK(w, r, out)
}

func (h *CertificateHandler) issue(w http.ResponseWriter, r *http.Request) {
	var req issueRequest
	if !readJSON(w, r, &req) {
		return
	}
	cert, err := h.certs.Issue(r.Context(), application.IssueInput{
		Domains:              normalize(req.Domains),
		AccountID:            req.AccountID,
		ContactID:            req.ContactID,
		Verification:         domain.VerificationType(req.Verification),
		DNSConfig:            req.DNSConfig,
		DNSProviderAccountID: req.DNSProviderAccountID,
		DeployTargetIDs:      req.DeployTargetIDs,
		CSRPEM:               req.CSRPEM,
		NotifyEvents:         notifyEventsFromStrings(req.NotifyEvents),
	})
	if err != nil {
		status := mapError(err)
		// 签发失败但证书记录已建立（cert 非 nil），返回 422 携带证书信息（错误信封）
		if status == http.StatusInternalServerError && cert != nil {
			writeErrorWithData(w, r, http.StatusUnprocessableEntity, err.Error(), map[string]any{
				"certificate": toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())),
			})
			return
		}
		writeError(w, r, status, err.Error())
		return
	}
	writeJSON(w, r, http.StatusCreated, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

func (h *CertificateHandler) get(w http.ResponseWriter, r *http.Request) {
	cert, err := h.certs.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

// verifyDomains 从服务端探测证书域名的 TLS、证书匹配与 canonical 跳转。
// 由管理员/操作员手动触发，避免部署后自动探测受内网/防火墙影响造成误报。
func (h *CertificateHandler) verifyDomains(w http.ResponseWriter, r *http.Request) {
	cert, err := h.certs.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	checks := domaincheck.Verify(ctx, cert.Domains, cert.PrimaryDomain)
	writeOK(w, r, map[string]any{
		"canonical": cert.PrimaryDomain,
		"checks":    checks,
	})
}

func (h *CertificateHandler) orders(w http.ResponseWriter, r *http.Request) {
	orders, err := h.certs.Orders(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	out := make([]orderResponse, 0, len(orders))
	for _, o := range orders {
		out = append(out, toOrderResponse(o))
	}
	writeOK(w, r, out)
}

type renewRequest struct {
	DNSConfig            map[string]string `json:"dns_config"`
	DNSProviderAccountID string            `json:"dns_provider_account_id"`
}

func (h *CertificateHandler) renew(w http.ResponseWriter, r *http.Request) {
	var req renewRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, err.Error())
		return
	}
	cert, err := h.certs.Renew(r.Context(), chi.URLParam(r, "id"), req.DNSConfig, req.DNSProviderAccountID)
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

func (h *CertificateHandler) revoke(w http.ResponseWriter, r *http.Request) {
	if err := h.certs.Revoke(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	writeOK(w, r, map[string]bool{"ok": true})
}

func (h *CertificateHandler) delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.certs.Delete(r.Context(), id); err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	// 清理该证书的部署记录
	if h.deploy != nil {
		_ = h.deploy.ClearRecords(r.Context(), id)
	}
	writeOK(w, r, map[string]bool{"ok": true})
}

func (h *CertificateHandler) importCert(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if !readJSON(w, r, &req) {
		return
	}
	var cert *domain.Certificate
	var err error
	if req.PFX != "" {
		// PFX 导入：多域名从证书 SAN 自动提取
		pfxData, derr := base64.StdEncoding.DecodeString(req.PFX)
		if derr != nil {
			writeError(w, r, http.StatusBadRequest, "PFX 内容不是有效的 base64")
			return
		}
		cert, err = h.certs.ImportPFX(r.Context(), pfxData, req.PFXPassword, domain.VerificationType(req.Verification), notifyEventsFromStrings(req.NotifyEvents))
	} else {
		cert, err = h.certs.Import(r.Context(), normalize(req.Domains), req.Certificate, req.PrivateKey,
			domain.VerificationType(req.Verification), notifyEventsFromStrings(req.NotifyEvents))
	}
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	if len(req.DeployTargetIDs) > 0 {
		cert.DeployTargetIDs = req.DeployTargetIDs
		if err := h.certs.UpdateTargets(r.Context(), cert.ID, req.DeployTargetIDs); err != nil {
			writeError(w, r, mapError(err), err.Error())
			return
		}
	}
	writeJSON(w, r, http.StatusCreated, toCertResponseWithDNS(cert, h.dnsAccountsMap(r.Context())))
}

func (h *CertificateHandler) download(w http.ResponseWriter, r *http.Request) {
	cert, err := h.certs.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, mapError(err), err.Error())
		return
	}
	// format 优先（zip 打包）；未传时兼容旧 kind 单文件下载
	if format := r.URL.Query().Get("format"); format != "" {
		h.downloadFormat(w, r, cert, format)
		return
	}
	h.downloadLegacy(w, r, cert, r.URL.Query().Get("kind"))
}

// downloadFormat 按服务器格式打包 zip 下载。含私钥的格式需操作权限 + 审计。
func (h *CertificateHandler) downloadFormat(w http.ResponseWriter, r *http.Request, cert *domain.Certificate, format string) {
	if format == "jks" || format == "root" {
		writeError(w, r, http.StatusNotImplemented, "该格式即将支持")
		return
	}
	if !certbundle.FormatSupported(format) {
		writeError(w, r, http.StatusBadRequest, "不支持的格式")
		return
	}
	priv := ""
	if cert.PrivateKeyEnc != "" {
		if dec, derr := h.cryptor.DecryptString(cert.PrivateKeyEnc); derr == nil {
			priv = dec
		}
	}
	if priv == "" {
		writeError(w, r, http.StatusNotFound, "无私钥")
		return
	}
	if !h.authorizeKeyAccess(w, r, cert, "format="+format) {
		return
	}

	data, zipName, err := certbundle.BuildFormatZip(cert.CertificatePEM, priv, format)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	filename := cert.PrimaryDomain + "-" + zipName
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	_, _ = w.Write(data)
}

// downloadLegacy 兼容旧 ?kind= 单文件下载
func (h *CertificateHandler) downloadLegacy(w http.ResponseWriter, r *http.Request, cert *domain.Certificate, kind string) {
	var body string
	var filename, contentType string
	sensitive := false
	switch kind {
	case "key":
		sensitive = true
		if cert.PrivateKeyEnc == "" {
			writeError(w, r, http.StatusNotFound, "无私钥")
			return
		}
		priv, err := h.cryptor.DecryptString(cert.PrivateKeyEnc)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "私钥解密失败")
			return
		}
		body = priv
		filename = cert.PrimaryDomain + ".key"
		contentType = "application/x-pem-file"
	case "pem":
		body = cert.CertificatePEM
		filename = cert.PrimaryDomain + ".pem"
		contentType = "application/x-pem-file"
	case "fullchain":
		sensitive = true // 含私钥
		priv := ""
		if cert.PrivateKeyEnc != "" {
			if dec, err := h.cryptor.DecryptString(cert.PrivateKeyEnc); err == nil {
				priv = dec
			}
		}
		body = cert.CertificatePEM + "\n" + priv
		filename = cert.PrimaryDomain + "-bundle.pem"
		contentType = "application/x-pem-file"
	default:
		body = cert.CertificatePEM
		filename = cert.PrimaryDomain + ".crt"
		contentType = "application/x-x509-ca-cert"
	}
	// 含私钥的下载：需要操作权限 + 审计（07-auth §7.6）
	if sensitive {
		if !h.authorizeKeyAccess(w, r, cert, "kind="+kind) {
			return
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	_, _ = w.Write([]byte(body))
}

// authorizeKeyAccess 校验含私钥下载权限并写审计；通过返回 true
func (h *CertificateHandler) authorizeKeyAccess(w http.ResponseWriter, r *http.Request, cert *domain.Certificate, detail string) bool {
	p := userFrom(r.Context())
	if p == nil || p.User.Role == domain.RoleReadonly {
		writeError(w, r, http.StatusForbidden, "无权限下载私钥")
		return false
	}
	_ = h.audit.Append(r.Context(), &domain.AuditLog{
		UserID:    p.User.ID,
		Username:  p.User.Username,
		Action:    domain.AuditCertKeyAccess,
		Resource:  cert.PrimaryDomain,
		Detail:    detail,
		IP:        clientIP(r),
		UserAgent: r.UserAgent(),
		CreatedAt: time.Now(),
	})
	return true
}

func normalize(d []string) []string {
	out := make([]string, 0, len(d))
	for _, x := range d {
		x = domain.NormalizeDomain(x)
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// countPEMCerts 统计 PEM 中 CERTIFICATE 块的数量。
// 1 表示只有叶子证书（部署到移动端通常需要中间证书）。
func countPEMCerts(certPEM string) int {
	n := 0
	rest := []byte(certPEM)
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			n++
		}
	}
	return n
}
