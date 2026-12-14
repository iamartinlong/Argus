/** 与后端一致的域名规范化：小写、去首尾空白、去尾点 */
export function normalizeDomainToken(token: string): string {
  return token.trim().toLowerCase().replace(/\.$/, "")
}

/**
 * 解析输入文本为域名 token：逗号/空格分隔，规范化，去重保序。
 */
export function parseDomainTokens(input: string): string[] {
  if (!input) return []
  const out: string[] = []
  for (const raw of input.split(/[\s,]+/)) {
    const d = normalizeDomainToken(raw)
    if (d && !out.includes(d)) out.push(d)
  }
  return out
}

export function isWildcardDomain(domain: string): boolean {
  return domain.includes("*")
}

// 常见二级后缀：用于判断 ab.com.cn 这类是否为裸域（避免把 api.ab.com 当成裸域）
const COMMON_SECOND_LEVELS = new Set(["com", "net", "org", "gov", "edu", "ac", "co"])

function isLikelyApex(domain: string): boolean {
  const labels = domain.split(".")
  if (labels.length === 2) return true
  return labels.length === 3 && COMMON_SECOND_LEVELS.has(labels[1])
}

function wwwCounterpart(domain: string): string | null {
  if (domain.startsWith("www.")) {
    const apex = domain.slice(4)
    return isLikelyApex(apex) ? apex : null
  }
  return isLikelyApex(domain) ? "www." + domain : null
}

/** 判断 domain 是否被 domains 中的通配符覆盖（如 www.ab.com 被 *.ab.com 覆盖） */
function coveredByWildcard(domain: string, domains: string[]): boolean {
  const labels = domain.split(".")
  if (labels.length < 2) return false
  return domains.includes("*." + labels.slice(1).join("."))
}

/**
 * 为主域名补一个 www / 裸域别名，保持主域名在第一位。
 * - 主域名是 www.ab.com → 补 ab.com
 * - 主域名是 ab.com → 补 www.ab.com
 * - 通配符不处理
 * - 已有别名（或被通配符覆盖）时不重复添加
 */
export function withWwwCounterpart(domains: string[]): string[] {
  if (domains.length === 0) return domains
  const primary = domains[0]
  if (isWildcardDomain(primary)) return domains
  const alias = wwwCounterpart(primary)
  if (!alias || domains.includes(alias) || coveredByWildcard(alias, domains)) return domains
  return [...domains, alias]
}

/**
 * 返回主域名缺失的 www / 裸域别名；已有别名、通配符覆盖或无法判断时返回 null。
 */
export function missingWwwAlias(domains: string[]): string | null {
  if (domains.length === 0) return null
  const primary = domains[0]
  if (!primary || isWildcardDomain(primary)) return null
  const alias = wwwCounterpart(primary)
  if (!alias) return null
  if (domains.includes(alias) || coveredByWildcard(alias, domains)) return null
  return alias
}
