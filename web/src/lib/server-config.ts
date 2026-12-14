export type JumpServerType = "nginx" | "apache" | "iis"

/** 正则转义域名中的点（用于 IIS/URL Rewrite 的 host 匹配） */
function escapeRegex(domain: string): string {
  return domain.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
}

/** 裸域/www 等别名（排除 canonical 与通配符） */
function aliasDomains(domains: string[], canonical: string): string[] {
  return domains.filter((d) => d !== canonical && !d.includes("*"))
}

/** 可参与跳转的域名（排除通配符，通配符不能作为 canonical URL） */
export function redirectableDomains(domains: string[]): string[] {
  const out = domains.filter((d) => d && !d.includes("*"))
  return out.length > 0 ? out : domains.filter(Boolean)
}

export function generateNginxConfig(domains: string[], canonical: string): string {
  const all = redirectableDomains(domains)
  const aliases = aliasDomains(all, canonical)
  const certDir = `/etc/nginx/certs/${canonical}`
  const blocks = [
    `# HTTP → HTTPS + canonical（一跳）`,
    `server {`,
    `    listen 80;`,
    `    server_name ${all.join(" ")};`,
    `    return 301 https://${canonical}$request_uri;`,
    `}`,
  ]
  if (aliases.length > 0) {
    blocks.push(
      ``,
      `# 其他域名 HTTPS → canonical`,
      `server {`,
      `    listen 443 ssl;`,
      `    server_name ${aliases.join(" ")};`,
      `    ssl_certificate     ${certDir}/fullchain.pem;`,
      `    ssl_certificate_key ${certDir}/privkey.pem;`,
      `    return 301 https://${canonical}$request_uri;`,
      `}`,
    )
  }
  blocks.push(
    ``,
    `# 主站`,
    `server {`,
    `    listen 443 ssl;`,
    `    server_name ${canonical};`,
    `    ssl_certificate     ${certDir}/fullchain.pem;`,
    `    ssl_certificate_key ${certDir}/privkey.pem;`,
    `    root /var/www/${canonical};`,
    `    # ...`,
    `}`,
  )
  return blocks.join("\n")
}

export function generateApacheConfig(domains: string[], canonical: string): string {
  const all = redirectableDomains(domains)
  const aliases = aliasDomains(all, canonical)
  const aliasLines = aliases.length > 0 ? [`    ServerAlias ${aliases.join(" ")}`] : []
  const rewriteLines =
    aliases.length > 0
      ? [
          `    RewriteEngine On`,
          `    RewriteCond %{HTTP_HOST} !^${escapeRegex(canonical)}$ [NC]`,
          `    RewriteRule ^ https://${canonical}%{REQUEST_URI} [R=301,L,QSA]`,
        ]
      : [`    # 只有一个域名时无需别名跳转`]
  return [
    `<VirtualHost *:80>`,
    `    ServerName ${canonical}`,
    ...aliasLines,
    `    Redirect permanent / https://${canonical}/`,
    `</VirtualHost>`,
    ``,
    `<VirtualHost *:443>`,
    `    ServerName ${canonical}`,
    ...aliasLines,
    `    SSLEngine on`,
    `    SSLCertificateFile      /path/fullchain.pem`,
    `    SSLCertificateKeyFile   /path/privkey.key`,
    ...rewriteLines,
    `    DocumentRoot /var/www/${canonical}`,
    `</VirtualHost>`,
  ].join("\n")
}

export function generateIISConfig(domains: string[], canonical: string): string {
  const all = redirectableDomains(domains)
  const aliases = aliasDomains(all, canonical)
  const conditions = [
    `            <add input="{HTTPS}" pattern="off" ignoreCase="true" />`,
  ]
  if (aliases.length > 0) {
    const pattern = `^(${aliases.map(escapeRegex).join("|")})$`
    conditions.push(
      `            <add input="{HTTP_HOST}" pattern="${pattern}" ignoreCase="true" />`,
    )
  }
  return [
    `<configuration>`,
    `  <system.webServer>`,
    `    <rewrite>`,
    `      <rules>`,
    `        <rule name="Canonical HTTPS" stopProcessing="true">`,
    `          <match url="(.*)" />`,
    `          <conditions logicalGrouping="MatchAny">`,
    ...conditions,
    `          </conditions>`,
    `          <action type="Redirect" url="https://${canonical}/{R:1}" redirectType="Permanent" />`,
    `        </rule>`,
    `      </rules>`,
    `    </rewrite>`,
    `  </system.webServer>`,
    `</configuration>`,
  ].join("\n")
}

export function generateJumpConfig(
  server: JumpServerType,
  domains: string[],
  canonical: string,
): string {
  switch (server) {
    case "apache":
      return generateApacheConfig(domains, canonical)
    case "iis":
      return generateIISConfig(domains, canonical)
    default:
      return generateNginxConfig(domains, canonical)
  }
}
