// Package certbundle 按服务器类型打包证书文件（zip），供 HTTP 下载与 MCP
// 下载工具共用（单一实现，避免两处逻辑漂移）。
package certbundle

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"github.com/iamartinlong/Argus/internal/infrastructure/deploy"
)

// File zip 包内单文件
type File struct {
	Name string
	Data []byte
}

// BuildZip 打包为 zip 字节
func BuildZip(files []File) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RandomPassword 生成 length 位字母数字随机密码（crypto/rand）
func RandomPassword(length int) (string, error) {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return "", err
		}
		out[i] = charset[n.Int64()]
	}
	return string(out), nil
}

// SupportedFormats 支持的服务器格式
var SupportedFormats = []string{"nginx", "apache", "iis", "tomcat", "other"}

// iisImportScript 随 IIS / Tomcat 下载包附带，解决手动导入时：
// 1) FriendlyName（IIS「名称」列）为空；2) 旧版 Windows 只把中间证书放进「个人」存储。
// 用 CN（取不到则 Subject）作为名称。
const iisImportScript = `# Argus IIS / Tomcat PFX 导入脚本（请以管理员身份运行 PowerShell）
# 用法：将本文件与 cert.pfx、password.txt 放在同一目录，右键「使用 PowerShell 运行」
$ErrorActionPreference = 'Stop'
$dir = if ($PSScriptRoot) { $PSScriptRoot } else { Split-Path -Parent $MyInvocation.MyCommand.Path }
$pfxPath = Join-Path $dir 'cert.pfx'
$passwordPath = Join-Path $dir 'password.txt'
if (-not (Test-Path $pfxPath)) { throw "未找到 cert.pfx" }
if (-not (Test-Path $passwordPath)) { throw "未找到 password.txt" }
$pfxPass = (Get-Content $passwordPath -Raw).Trim()
$secure = ConvertTo-SecureString $pfxPass -AsPlainText -Force
$cert = Import-PfxCertificate -FilePath $pfxPath -CertStoreLocation Cert:\LocalMachine\My -Password $secure

# 旧版 Windows 的 Import-PfxCertificate 可能只把中间证书放进「个人」存储；
# 显式写入「中间证书颁发机构」，确保 IIS / 客户端能拿到完整链。
try {
    $pfxData = Get-PfxData -FilePath $pfxPath -Password $secure
    $caStore = New-Object System.Security.Cryptography.X509Certificates.X509Store('CA', 'LocalMachine')
    $caStore.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
    try {
        foreach ($ca in @($pfxData.OtherCertificates)) {
            if ($ca -and $ca.Subject -ne $ca.Issuer) { $caStore.Add($ca) }
        }
    } finally { $caStore.Close() }
} catch {
    Write-Warning "导入中间证书失败（证书链可能不完整）: $_"
}

# IIS「服务器证书」的「名称」列读 FriendlyName
$thumb = $cert.Thumbprint
$friendlyName = if ($cert.Subject -match 'CN=([^,]+)') { $Matches[1] } else { $cert.Subject }
try { (Get-Item "Cert:\LocalMachine\My\$thumb").FriendlyName = $friendlyName }
catch { Write-Warning "设置 FriendlyName 失败: $_" }

Write-Output "已导入证书: $thumb"
Write-Output "FriendlyName: $friendlyName"
Write-Output "下一步：在 IIS 站点绑定中选择该证书，或按部署文档用 appcmd/netsh 完成 https 绑定。"
`

// BuildFormatZip 按服务器格式打包证书 + 私钥，返回 (zip 字节, 文件名)。
// format 取值见 SupportedFormats；iis/tomcat 会生成 PFX 与随机密码文件。
func BuildFormatZip(certPEM, privKeyPEM, format string) ([]byte, string, error) {
	var files []File
	switch format {
	case "nginx", "other":
		leafName := "fullchain.pem"
		if format == "other" {
			leafName = "cert.pem"
		}
		files = []File{
			{Name: leafName, Data: []byte(certPEM)},
			{Name: "privkey.pem", Data: []byte(privKeyPEM)},
		}
	case "apache":
		leaf, chain, err := deploy.SplitChain(certPEM)
		if err != nil {
			return nil, "", fmt.Errorf("证书解析失败: %w", err)
		}
		// 必须同时提供中间证书：只给叶子证书时，桌面浏览器可能靠 AIA 自动补链，
		// 移动端不会——表现为 NET::ERR_CERT_AUTHORITY_INVALID。
		files = []File{
			{Name: "cert.crt", Data: []byte(leaf)}, // 叶子证书（SSLCertificateFile）
			{Name: "privkey.key", Data: []byte(privKeyPEM)},
		}
		if chain != "" {
			// Apache 2.2/2.4 经典配置：SSLCertificateChainFile chain.crt
			files = append(files, File{Name: "chain.crt", Data: []byte(chain)})
		}
		// Apache 2.4.8+ 可直接把整链放进 SSLCertificateFile
		files = append(files, File{Name: "fullchain.pem", Data: []byte(certPEM)})
	case "iis", "tomcat":
		password, err := RandomPassword(16)
		if err != nil {
			return nil, "", fmt.Errorf("生成密码失败: %w", err)
		}
		pfx, err := deploy.BuildPFX(certPEM, privKeyPEM, password)
		if err != nil {
			return nil, "", fmt.Errorf("合成 PFX 失败: %w", err)
		}
		files = []File{
			{Name: "cert.pfx", Data: pfx},
			{Name: "password.txt", Data: []byte(password)},
			{Name: "import.ps1", Data: []byte(strings.ReplaceAll(iisImportScript, "\n", "\r\n"))},
		}
	default:
		return nil, "", fmt.Errorf("不支持的格式 %q", format)
	}
	data, err := BuildZip(files)
	if err != nil {
		return nil, "", fmt.Errorf("打包失败: %w", err)
	}
	return data, format + ".zip", nil
}

// FormatSupported 格式是否支持
func FormatSupported(format string) bool {
	for _, f := range SupportedFormats {
		if f == format {
			return true
		}
	}
	return false
}
