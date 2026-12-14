import { describe, expect, it } from "vitest"
import {
  missingWwwAlias,
  parseDomainTokens,
  withWwwCounterpart,
} from "./domains"

describe("parseDomainTokens", () => {
  it("规范化、去重保序", () => {
    expect(parseDomainTokens("A.com, b.com  A.COM c.com.")).toEqual([
      "a.com",
      "b.com",
      "c.com",
    ])
    expect(parseDomainTokens("")).toEqual([])
  })
})

describe("withWwwCounterpart", () => {
  it("裸域补 www", () => {
    expect(withWwwCounterpart(["ab.com"])).toEqual(["ab.com", "www.ab.com"])
  })

  it("www 补裸域，且主域名保持在第一位", () => {
    expect(withWwwCounterpart(["www.ab.com"])).toEqual(["www.ab.com", "ab.com"])
  })

  it("已有对应域名时不重复添加", () => {
    expect(withWwwCounterpart(["ab.com", "www.ab.com"])).toEqual([
      "ab.com",
      "www.ab.com",
    ])
  })

  it("通配符不补全", () => {
    expect(withWwwCounterpart(["*.ab.com"])).toEqual(["*.ab.com"])
    // 通配符已覆盖 www
    expect(withWwwCounterpart(["ab.com", "*.ab.com"])).toEqual([
      "ab.com",
      "*.ab.com",
    ])
  })

  it("api / mail 等子域不自动补 www", () => {
    expect(withWwwCounterpart(["api.ab.com"])).toEqual(["api.ab.com"])
    expect(withWwwCounterpart(["detail.example.com"])).toEqual(["detail.example.com"])
  })

  it("国别后缀裸域（ab.com.cn）也能补 www", () => {
    expect(withWwwCounterpart(["ab.com.cn"])).toEqual(["ab.com.cn", "www.ab.com.cn"])
  })

  it("其他 SAN 不受到影响", () => {
    expect(withWwwCounterpart(["ab.com", "api.ab.com"])).toEqual([
      "ab.com",
      "api.ab.com",
      "www.ab.com",
    ])
  })
})

describe("missingWwwAlias", () => {
  it("裸域缺少 www", () => {
    expect(missingWwwAlias(["ab.com"])).toBe("www.ab.com")
  })

  it("www 缺少裸域", () => {
    expect(missingWwwAlias(["www.ab.com"])).toBe("ab.com")
  })

  it("已有对应域名或通配符覆盖时不提示", () => {
    expect(missingWwwAlias(["ab.com", "www.ab.com"])).toBeNull()
    expect(missingWwwAlias(["ab.com", "*.ab.com"])).toBeNull()
    expect(missingWwwAlias(["*.ab.com"])).toBeNull()
  })

  it("子域与空值不提示", () => {
    expect(missingWwwAlias(["api.ab.com"])).toBeNull()
    expect(missingWwwAlias([])).toBeNull()
  })
})
