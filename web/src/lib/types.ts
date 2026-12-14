export interface Certificate {
  id: string
  domains: string[]
  primary_domain: string
  provider: string
  status: "pending" | "valid" | "expiring" | "expired" | "revoked" | "failed"
  issuer_ca: string
  not_before: string
  not_after: string
  verification: string
  deploy_target_ids: string[]
  notify_events: string[]
  domain_id: string
  domain_name: string
  last_error: string
  created_at: string
  updated_at: string
  days_to_expire: number
  /** DNS-01 验证凭据来源（凭据本身永不返回） */
  dns_provider_account_id: string
  dns_provider_account_name: string
  dns_provider: string
  /** true = 未绑账户但签发时手动填了凭据 */
  dns_manual_config: boolean
  /** 是否参与调度器自动续期（关闭后仍收到期提醒） */
  auto_renew: boolean
  /** 证书链中的证书数量（1 = 只有叶子证书，通常缺少中间证书） */
  chain_count: number
}

export interface Order {
  id: string
  type: string
  status: string
  error: string
  attempts: number
  started_at: string
  finished_at: string
}

export interface AcmeAccount {
  id: string
  provider: string
  name: string
  directory_url: string
  contact: string
  eab_kid?: string
  has_eab: boolean
  has_credentials: boolean
  status: string
  last_error: string
  created_at: string
  updated_at?: string
  config?: Record<string, string>
}

export interface ContactPerson {
  id: string
  name: string
  email: string
  phone: string
  created_at: string
  updated_at: string
}

export interface DnsProviderAccount {
  id: string
  name: string
  provider: string
  has_credentials: boolean
  status: string
  last_error: string
  created_at: string
  updated_at: string
  config?: Record<string, string>
}

export interface Stats {
  total_certificates: number
  expiring_within_30d: number
  expired: number
  auto_renew_success_rate: number
  renewal_trend: { month: string; success: number; total: number }[]
  deploy_success_rate: number
  notify_success_rate: number
}

// NotificationEventItem 通知事件元数据（规则/表单/详情页共用）
export interface NotificationEventItem {
  value: string
  label: string
}

export const NOTIFICATION_EVENTS: NotificationEventItem[] = [
  { value: "cert_expiring", label: "到期提醒" },
  { value: "renew_success", label: "续期成功" },
  { value: "renew_failed", label: "续期失败" },
  { value: "issue_success", label: "签发成功" },
  { value: "issue_failed", label: "签发失败" },
  { value: "deploy_success", label: "部署成功" },
  { value: "deploy_failed", label: "部署失败" },
]

// 域名台账期望状态
export type DomainExpectedStatus = "must_have_cert" | "monitor_only"

// 域名覆盖状态（后端实时计算）
export type DomainCoverage = "missing" | "expiring" | "expired" | "covered" | "monitor"

// 域名台账项（创建/更新返回的裸字段）
export interface Domain {
  id: string
  name: string
  expected_status: DomainExpectedStatus
  source: string
  note: string
  tags: string[]
  /** 主域名：签发/续期该域名时自动带出 www / 裸域别名 */
  canonical: boolean
  created_at: string
  updated_at: string
}

// 台账富化行：Domain 字段 + 覆盖状态与当前证书（列表接口返回）
export interface DomainLedgerItem extends Domain {
  coverage: DomainCoverage
  days_to_expire: number | null
  cert_count: number
  current_cert: {
    id: string
    primary_domain: string
    status: string
    provider: string
    not_after: string
  } | null
}