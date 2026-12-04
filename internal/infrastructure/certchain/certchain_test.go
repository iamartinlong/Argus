package certchain

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testCA struct {
	cert *x509.Certificate
	key  *rsa.PrivateKey
	der  []byte
}

func newTestCA(t *testing.T, cn string, parent *testCA, aia []string) *testCA {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * 365 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		IssuingCertificateURL: aia,
	}
	parentCert, parentKey := tmpl, key
	if parent != nil {
		parentCert, parentKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parentCert, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &testCA{cert: cert, key: key, der: der}
}

func (ca *testCA) issueLeaf(t *testing.T, domain string, aia []string) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: domain},
		DNSNames:              []string{domain},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IssuingCertificateURL: aia,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), key
}

func pemOf(t *testing.T, ca *testCA) string {
	t.Helper()
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.der}))
}

// 已经包含中间证书时不做任何网络请求
func TestCompleteNoopWhenChainPresent(t *testing.T) {
	ca := newTestCA(t, "Test CA", nil, nil)
	leaf, _ := ca.issueLeaf(t, "present.example.com", nil)

	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	out, changed, err := Complete(context.Background(), leaf+pemOf(t, ca), AllowPrivateNetwork())
	if err != nil || changed {
		t.Fatalf("不应改动已有链：changed=%v err=%v", changed, err)
	}
	if out != leaf+pemOf(t, ca) {
		t.Fatal("返回值应与输入一致")
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("已有链时不应发起网络请求")
	}
}

// 自签证书无需补链
func TestCompleteSelfSignedNoop(t *testing.T) {
	root := newTestCA(t, "Self Signed", nil, []string{"http://127.0.0.1:1/should-not-fetch"})
	pemStr := pemOf(t, root)
	out, changed, err := Complete(context.Background(), pemStr, AllowPrivateNetwork())
	if err != nil || changed || out != pemStr {
		t.Fatalf("自签证书不应改动：changed=%v err=%v", changed, err)
	}
}

// newChain 构造 根 → 中间 → 叶子（中间证书不带 AIA，叶子 AIA 指向中间证书）
func newChain(t *testing.T, domain string, interAIA []string) (*testCA, *testCA, string) {
	t.Helper()
	root := newTestCA(t, "Test Root CA", nil, nil)
	inter := newTestCA(t, "Test Intermediate CA", root, interAIA)
	leaf, _ := inter.issueLeaf(t, domain, nil)
	return root, inter, leaf
}

// 单层链：通过 AIA 拉取中间证书
func TestCompleteFetchesIntermediate(t *testing.T) {
	var inter *testCA
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ca.der" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/pkix-cert")
		_, _ = w.Write(inter.der)
	}))
	defer srv.Close()

	_, inter, _ = newChain(t, "unused.example.com", nil)
	leaf, _ := inter.issueLeaf(t, "leaf.example.com", []string{srv.URL + "/ca.der"})

	out, changed, err := Complete(context.Background(), leaf, AllowPrivateNetwork())
	if err != nil {
		t.Fatalf("补链失败: %v", err)
	}
	if !changed {
		t.Fatal("应补入中间证书")
	}
	got, perr := parseChainPEM(out)
	if perr != nil {
		t.Fatalf("解析补链结果失败: %v", perr)
	}
	if len(got) != 2 {
		t.Fatalf("应得到 2 张证书，got %d:\n%s", len(got), out)
	}
	if got[0].Subject.CommonName != "leaf.example.com" || got[1].Subject.CommonName != inter.cert.Subject.CommonName {
		t.Fatalf("链顺序/内容不正确: %s -> %s", got[0].Subject, got[1].Subject)
	}
}

// 三层链：只补中间证书，不下发根证书
func TestCompleteMultiLevelStopsBeforeRoot(t *testing.T) {
	var root, intermediate *testCA
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/intermediate.der":
			_, _ = w.Write(intermediate.der)
		case "/root.der":
			_, _ = w.Write(root.der)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root = newTestCA(t, "Test Root CA", nil, nil)
	intermediate = newTestCA(t, "Test Intermediate CA", root, []string{srv.URL + "/root.der"})
	leaf, _ := intermediate.issueLeaf(t, "multi.example.com", []string{srv.URL + "/intermediate.der"})

	out, changed, err := Complete(context.Background(), leaf, AllowPrivateNetwork())
	if err != nil {
		t.Fatalf("补链失败: %v", err)
	}
	if !changed {
		t.Fatal("应补入中间证书")
	}
	if n := strings.Count(out, "BEGIN CERTIFICATE"); n != 2 {
		t.Fatalf("应得到 叶子+中间 共 2 张，got %d", n)
	}
	if strings.Contains(out, base64Body(pemOf(t, root))) {
		t.Fatal("不应下发根证书")
	}
}

// AIA 返回错误证书时不追加
func TestCompleteRejectsWrongIssuer(t *testing.T) {
	other := newTestCA(t, "Unrelated CA", nil, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(other.der)
	}))
	defer srv.Close()

	ca := newTestCA(t, "Real CA", nil, nil)
	leaf, _ := ca.issueLeaf(t, "wrong.example.com", []string{srv.URL + "/ca.der"})

	out, changed, err := Complete(context.Background(), leaf, AllowPrivateNetwork())
	if err == nil {
		t.Fatal("应返回签名校验错误")
	}
	if changed || out != leaf {
		t.Fatal("不应改动证书")
	}
}

// 默认配置拒绝私网地址（防 SSRF）
func TestCompleteBlocksPrivateNetwork(t *testing.T) {
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("NO_PROXY", "")
	var ca *testCA
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(ca.der)
	}))
	defer srv.Close()

	ca = newTestCA(t, "Private CA", nil, nil)
	leaf, _ := ca.issueLeaf(t, "ssrf.example.com", []string{srv.URL + "/ca.der"})

	out, changed, err := Complete(context.Background(), leaf)
	if err == nil {
		t.Fatal("应拒绝私网地址")
	}
	if changed || out != leaf {
		t.Fatal("不应改动证书")
	}
}

// AIA 响应可能是 PEM
func TestCompleteAcceptsPEMResponse(t *testing.T) {
	var inter *testCA
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(pemOf(t, inter)))
	}))
	defer srv.Close()

	_, inter, _ = newChain(t, "unused.example.com", nil)
	leaf, _ := inter.issueLeaf(t, "pem.example.com", []string{srv.URL + "/ca.pem"})

	out, changed, err := Complete(context.Background(), leaf, AllowPrivateNetwork())
	if err != nil || !changed {
		t.Fatalf("PEM 响应应可补链：changed=%v err=%v", changed, err)
	}
	if n := strings.Count(out, "BEGIN CERTIFICATE"); n != 2 {
		t.Fatalf("got %d 张证书", n)
	}
}

// AIA 返回 404 时保持原样并返回错误
func TestCompleteHTTPErrorKeepsOriginal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer srv.Close()

	ca := newTestCA(t, "Missing CA", nil, nil)
	leaf, _ := ca.issueLeaf(t, "missing.example.com", []string{srv.URL + "/missing.cer"})

	out, changed, err := Complete(context.Background(), leaf, AllowPrivateNetwork())
	if err == nil || changed || out != leaf {
		t.Fatalf("404 应保持原样：changed=%v err=%v", changed, err)
	}
}

// 无效 PEM 直接报错
func TestCompleteInvalidPEM(t *testing.T) {
	if _, _, err := Complete(context.Background(), "not a cert"); err == nil {
		t.Fatal("无效 PEM 应报错")
	}
}

func base64Body(pemStr string) string {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return ""
	}
	return hex.EncodeToString(sha1Sum(block.Bytes))
}

func sha1Sum(b []byte) []byte {
	s := sha1.Sum(b)
	return s[:]
}
