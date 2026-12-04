// Package testcert 提供**不依赖任何生产代码**的测试证书/密钥生成工具。
//
// 与 testutil 拆开的原因：testutil 的 live_server.go 会拖入整个
// delivery/httpapi 依赖树，导致叶子包（如 internal/infrastructure/certbundle）
// 的测试无法复用这里的证书生成函数（import cycle）。本包只依赖标准库
// 与 golang.org/x/crypto/ssh，任何包都可以安全导入。
package testcert

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"

	"golang.org/x/crypto/ssh"
)

// GenEd25519Key 生成测试 SSH 密钥对，返回公钥行与私钥 PEM。
func GenEd25519Key() (publicKey, privateKeyPEM string, err error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return "", "", err
	}
	pub := ssh.MarshalAuthorizedKey(signer.PublicKey())
	privPEM, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		return "", "", err
	}
	return string(pub), string(pem.EncodeToMemory(privPEM)), nil
}

// GenTestCert 生成自签 ECDSA 证书 + 私钥（PEM）。
func GenTestCert(cn string) (certPEM, keyPEM string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		DNSNames:     []string{cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})), nil
}

// RandSuffix 生成 8 位随机十六进制后缀（容器/卷命名唯一化）。
func RandSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
