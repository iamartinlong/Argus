package certbundle

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"strings"
	"testing"

	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"github.com/iamartinlong/Argus/internal/testcert"
)

// readZip 解压并返回 文件名 → 内容
func readZip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("不是合法 zip: %v", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = b
	}
	return out
}

// testPair 生成自签证书与私钥 PEM。
// 用 testcert（纯 stdlib 依赖）而非 testutil——后者会拖入 httpapi 造成 import cycle，
// 这正是 T9 拆分 testutil 的原因。
func testPair(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	c, k, err := testcert.GenTestCert("bundle.example.com")
	if err != nil {
		t.Fatalf("GenTestCert: %v", err)
	}
	return c, k
}

// ecKeyDER 取 EC 私钥 PEM 的 DER（与 x509.MarshalECPrivateKey 输出可比）
func ecKeyDER(t *testing.T, keyPEM string) []byte {
	t.Helper()
	block, _ := pem.Decode([]byte(keyPEM))
	if block == nil {
		t.Fatalf("私钥 PEM 解析失败")
	}
	return block.Bytes
}

func TestBuildZip(t *testing.T) {
	data, err := BuildZip([]File{
		{Name: "a.txt", Data: []byte("alpha")},
		{Name: "dir/b.txt", Data: []byte("beta")},
	})
	if err != nil {
		t.Fatalf("BuildZip: %v", err)
	}
	files := readZip(t, data)
	if len(files) != 2 {
		t.Fatalf("expected 2 entries, got %d: %v", len(files), files)
	}
	if string(files["a.txt"]) != "alpha" || string(files["dir/b.txt"]) != "beta" {
		t.Fatalf("content mismatch: %v", files)
	}
}

func TestBuildZipEmpty(t *testing.T) {
	data, err := BuildZip(nil)
	if err != nil {
		t.Fatalf("BuildZip(nil): %v", err)
	}
	if files := readZip(t, data); len(files) != 0 {
		t.Fatalf("expected empty zip, got %v", files)
	}
}

func TestRandomPassword(t *testing.T) {
	const n = 16
	p, err := RandomPassword(n)
	if err != nil {
		t.Fatalf("RandomPassword: %v", err)
	}
	if len(p) != n {
		t.Fatalf("length = %d, want %d", len(p), n)
	}
	// 仅字母数字（避免 shell/配置文件转义问题）
	for _, c := range p {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			t.Fatalf("unexpected char %q in password %q", c, p)
		}
	}
	// 两次调用不应相同（crypto/rand）
	p2, _ := RandomPassword(n)
	if p == p2 {
		t.Fatal("two passwords identical — randomness broken")
	}
}

func TestFormatSupported(t *testing.T) {
	for _, f := range SupportedFormats {
		if !FormatSupported(f) {
			t.Errorf("%q should be supported", f)
		}
	}
	for _, f := range []string{"", "jks", "root", "NGINX", "pem"} {
		if FormatSupported(f) {
			t.Errorf("%q should NOT be supported", f)
		}
	}
}

// PEM 类格式：nginx / apache / other 应含证书与私钥文件，内容原样落入
func TestBuildFormatZipPEMFormats(t *testing.T) {
	certPEM, keyPEM := testPair(t)
	cases := map[string]map[string]string{
		"nginx":  {"fullchain.pem": certPEM, "privkey.pem": keyPEM},
		"other":  {"cert.pem": certPEM, "privkey.pem": keyPEM},
		"apache": {"cert.crt": "", "privkey.key": keyPEM, "fullchain.pem": certPEM},
	}
	for format, want := range cases {
		data, name, err := BuildFormatZip(certPEM, keyPEM, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if name != format+".zip" {
			t.Errorf("%s: filename = %q", format, name)
		}
		files := readZip(t, data)
		if len(files) != len(want) {
			t.Fatalf("%s: expected %d entries, got %v", format, len(want), files)
		}
		for f, content := range want {
			got, ok := files[f]
			if !ok {
				t.Errorf("%s: missing %s (got %v)", format, f, files)
				continue
			}
			if content != "" && string(got) != content {
				t.Errorf("%s: %s content mismatch", format, f)
			}
		}
	}
}

// PFX 类格式：iis / tomcat 生成的 PFX 必须能用 password.txt 里的密码解开，
// 且解出的证书 CN 与私钥均与输入一致（强校验，防"合成成功但打不开"）。
func TestBuildFormatZipPFXFormats(t *testing.T) {
	certPEM, keyPEM := testPair(t)
	wantKeyDER := ecKeyDER(t, keyPEM)
	for _, format := range []string{"iis", "tomcat"} {
		data, name, err := BuildFormatZip(certPEM, keyPEM, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if name != format+".zip" {
			t.Errorf("%s: filename = %q", format, name)
		}
		files := readZip(t, data)
		pfx, ok := files["cert.pfx"]
		if !ok {
			t.Fatalf("%s: missing cert.pfx (got %v)", format, files)
		}
		pw, ok := files["password.txt"]
		if !ok {
			t.Fatalf("%s: missing password.txt", format)
		}
		password := strings.TrimSpace(string(pw))
		if len(password) != 16 {
			t.Errorf("%s: password length = %d, want 16", format, len(password))
		}
		script, ok := files["import.ps1"]
		if !ok {
			t.Fatalf("%s: missing import.ps1", format)
		}
		for _, want := range []string{"Import-PfxCertificate", "FriendlyName", "password.txt"} {
			if !strings.Contains(string(script), want) {
				t.Errorf("%s: import.ps1 missing %q", format, want)
			}
		}

		priv, leaf, _, err := pkcs12.DecodeChain(pfx, password)
		if err != nil {
			t.Fatalf("%s: PFX 无法用 password.txt 解开: %v", format, err)
		}
		if leaf == nil || leaf.Subject.CommonName != "bundle.example.com" {
			t.Errorf("%s: PFX 内证书 CN 不符: %+v", format, leaf)
		}
		ecKey, ok := priv.(*ecdsa.PrivateKey)
		if !ok {
			t.Fatalf("%s: PFX 内私钥类型 %T，期望 *ecdsa.PrivateKey", format, priv)
		}
		gotKeyDER, err := x509.MarshalECPrivateKey(ecKey)
		if err != nil {
			t.Fatalf("%s: MarshalECPrivateKey: %v", format, err)
		}
		if !bytes.Equal(wantKeyDER, gotKeyDER) {
			t.Errorf("%s: PFX 内私钥与输入不一致", format)
		}
	}
}

// Apache 下载包必须带中间证书：只给叶子证书时桌面可能靠 AIA 补链，
// 移动端不会——表现为 NET::ERR_CERT_AUTHORITY_INVALID。
func TestBuildFormatZipApacheKeepsChain(t *testing.T) {
	leafPEM, keyPEM := testPair(t)
	caPEM, _ := testPair(t) // 另一张自签证书，充当中间证书
	chain := leafPEM + caPEM

	data, _, err := BuildFormatZip(chain, keyPEM, "apache")
	if err != nil {
		t.Fatalf("apache: %v", err)
	}
	files := readZip(t, data)
	for _, want := range []string{"cert.crt", "privkey.key", "chain.crt", "fullchain.pem"} {
		if _, ok := files[want]; !ok {
			t.Errorf("apache 包缺少 %s（got %v）", want, keysOfZip(files))
		}
	}
	// cert.crt 只含叶子（1 个 CERTIFICATE 块）
	if n := strings.Count(string(files["cert.crt"]), "BEGIN CERTIFICATE"); n != 1 {
		t.Errorf("cert.crt 应只含叶子证书，got %d 块", n)
	}
	// chain.crt 只含中间证书
	if n := strings.Count(string(files["chain.crt"]), "BEGIN CERTIFICATE"); n != 1 {
		t.Errorf("chain.crt 应含 1 个中间证书，got %d 块", n)
	}
	// fullchain.pem 含叶子 + 中间
	if n := strings.Count(string(files["fullchain.pem"]), "BEGIN CERTIFICATE"); n != 2 {
		t.Errorf("fullchain.pem 应含 2 个证书，got %d 块", n)
	}
}

// 自签（无中间证书）时不应产生空的 chain.crt
func TestBuildFormatZipApacheNoChainOmitsChainFile(t *testing.T) {
	certPEM, keyPEM := testPair(t)
	data, _, err := BuildFormatZip(certPEM, keyPEM, "apache")
	if err != nil {
		t.Fatal(err)
	}
	files := readZip(t, data)
	if _, ok := files["chain.crt"]; ok {
		t.Error("无中间证书时不应生成 chain.crt")
	}
	if _, ok := files["fullchain.pem"]; !ok {
		t.Error("应始终提供 fullchain.pem")
	}
}

func keysOfZip(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// 不支持的格式必须报错且不返回数据
func TestBuildFormatZipUnsupported(t *testing.T) {
	certPEM, keyPEM := testPair(t)
	for _, format := range []string{"", "jks", "root", "bogus"} {
		data, name, err := BuildFormatZip(certPEM, keyPEM, format)
		if err == nil {
			t.Fatalf("%q: expected error, got zip %q (%d bytes)", format, name, len(data))
		}
		if data != nil || name != "" {
			t.Fatalf("%q: expected nil data/name on error", format)
		}
	}
}

// 证书解析失败时 apache 应报错（SplitChain 失败路径）
func TestBuildFormatZipInvalidCert(t *testing.T) {
	data, _, err := BuildFormatZip("not a pem", "also not", "apache")
	if err == nil {
		t.Fatalf("expected error for invalid cert, got %d bytes", len(data))
	}
	if !strings.Contains(err.Error(), "证书解析失败") {
		t.Errorf("unexpected error message: %v", err)
	}
}
