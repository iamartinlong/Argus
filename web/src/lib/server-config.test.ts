import { describe, expect, it } from "vitest"
import {
  generateApacheConfig,
  generateIISConfig,
  generateNginxConfig,
  redirectableDomains,
} from "./server-config"

describe("redirectableDomains", () => {
  it("过滤通配符", () => {
    expect(redirectableDomains(["ab.com", "*.ab.com", "www.ab.com"])).toEqual([
      "ab.com",
      "www.ab.com",
    ])
  })

  it("全是通配符时原样返回（避免空配置）", () => {
    expect(redirectableDomains(["*.ab.com"])).toEqual(["*.ab.com"])
  })
})

describe("generateNginxConfig", () => {
  const cfg = generateNginxConfig(["ab.com", "www.ab.com"], "www.ab.com")

  it("80 端口一跳跳到 canonical", () => {
    expect(cfg).toContain("server_name ab.com www.ab.com;")
    expect(cfg).toContain("return 301 https://www.ab.com$request_uri;")
  })

  it("裸域 443 单独 301，主站使用同一张证书", () => {
    expect(cfg).toContain("server_name ab.com;")
    expect(cfg).toContain("/etc/nginx/certs/www.ab.com/fullchain.pem")
    expect(cfg).toContain("server_name www.ab.com;")
  })

  it("只有一个域名时不生成别名跳转块", () => {
    const single = generateNginxConfig(["ab.com"], "ab.com")
    expect(single.match(/listen 443 ssl;/g)).toHaveLength(1)
    expect(single.match(/return 301/g)).toHaveLength(1)
  })
})

describe("generateApacheConfig", () => {
  const cfg = generateApacheConfig(["ab.com", "www.ab.com"], "www.ab.com")

  it("包含 ServerAlias 与 canonical 跳转", () => {
    expect(cfg).toContain("ServerName www.ab.com")
    expect(cfg).toContain("ServerAlias ab.com")
    expect(cfg).toContain("RewriteCond %{HTTP_HOST} !^www\\.ab\\.com$ [NC]")
    expect(cfg).toContain("RewriteRule ^ https://www.ab.com%{REQUEST_URI} [R=301,L,QSA]")
  })

  it("只有一个域名时不生成 Rewrite", () => {
    const single = generateApacheConfig(["ab.com"], "ab.com")
    expect(single).not.toContain("RewriteCond")
    expect(single).toContain("只有一个域名时无需别名跳转")
  })
})

describe("generateIISConfig", () => {
  it("HTTPS 关闭或命中别名时跳 canonical（一次跳转）", () => {
    const cfg = generateIISConfig(["ab.com", "www.ab.com"], "www.ab.com")
    expect(cfg).toContain('<add input="{HTTPS}" pattern="off" ignoreCase="true" />')
    expect(cfg).toContain('<add input="{HTTP_HOST}" pattern="^(ab\\.com)$" ignoreCase="true" />')
    expect(cfg).toContain('url="https://www.ab.com/{R:1}"')
  })

  it("canonical 为裸域时匹配 www 别名", () => {
    const cfg = generateIISConfig(["ab.com", "www.ab.com"], "ab.com")
    expect(cfg).toContain('pattern="^(www\\.ab\\.com)$"')
    expect(cfg).toContain('url="https://ab.com/{R:1}"')
  })

  it("只有一个域名时只保留 HTTPS 条件", () => {
    const cfg = generateIISConfig(["ab.com"], "ab.com")
    expect(cfg).not.toContain("HTTP_HOST")
    expect(cfg).toContain('url="https://ab.com/{R:1}"')
  })
})
