package mcp

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// newProtocolSession 建立内存会话，返回客户端与底层服务器
func newProtocolSession(t *testing.T, cfg Config) *sdkmcp.ClientSession {
	t.Helper()
	server := NewServer(stubOps{}, "1.4.0", cfg)

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = server.sdk.Run(ctx, &sdkmcp.IOTransport{Reader: s2cR, Writer: c2sW})
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "t", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &sdkmcp.IOTransport{Reader: c2sR, Writer: s2cW}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// 默认（全权限）应暴露 3 个静态资源 + 1 个模板
func TestResourcesRegistered(t *testing.T) {
	cs := newProtocolSession(t, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list resources: %v", err)
	}
	uris := map[string]bool{}
	for _, r := range res.Resources {
		uris[r.URI] = true
	}
	for _, want := range []string{uriCertificates, uriExpiring, uriDomains} {
		if !uris[want] {
			t.Errorf("缺少资源 %s（got %v）", want, uris)
		}
	}

	tpl, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatalf("list templates: %v", err)
	}
	found := false
	for _, x := range tpl.ResourceTemplates {
		if x.URITemplate == uriCertTemplate {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少资源模板 %s", uriCertTemplate)
	}
}

// 只读 scope 也应能看资源（资源是只读能力）
func TestResourcesVisibleWithReadScope(t *testing.T) {
	cs := newProtocolSession(t, Config{Scopes: []string{"certificates:read"}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Resources) == 0 {
		t.Fatal("只读 scope 应能看到资源")
	}
}

// 无证书相关 scope（如仅 deploy:read）时不应注册资源
func TestResourcesHiddenWithoutScope(t *testing.T) {
	cs := newProtocolSession(t, Config{Scopes: []string{"deploy:read"}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Resources) != 0 {
		t.Fatalf("无 certificates:read 时不应有资源，got %d", len(res.Resources))
	}
}

// 读取资源：stub 返回空清单，应得到「无证书」提示
func TestReadCertificatesResource(t *testing.T) {
	cs := newProtocolSession(t, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	r, err := cs.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: uriCertificates})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(r.Contents) != 1 || !strings.Contains(r.Contents[0].Text, "无证书") {
		t.Fatalf("内容不符: %+v", r.Contents)
	}
}

// 资源模板：无效 URI 应报错
func TestReadCertificateTemplateInvalidURI(t *testing.T) {
	cs := newProtocolSession(t, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := cs.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "argus://certificates/"}); err == nil {
		t.Fatal("空 ID 应报错")
	}
}

// 提示模板：默认 2 个，且参数可解析
func TestPromptsRegistered(t *testing.T) {
	cs := newProtocolSession(t, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	list, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatalf("list prompts: %v", err)
	}
	names := map[string]bool{}
	for _, p := range list.Prompts {
		names[p.Name] = true
	}
	for _, want := range []string{"cert_health_check", "plan_renewal"} {
		if !names[want] {
			t.Errorf("缺少提示 %s（got %v）", want, names)
		}
	}

	got, err := cs.GetPrompt(ctx, &sdkmcp.GetPromptParams{
		Name:      "cert_health_check",
		Arguments: map[string]string{"within_days": "14"},
	})
	if err != nil {
		t.Fatalf("get prompt: %v", err)
	}
	if len(got.Messages) == 0 {
		t.Fatal("提示消息为空")
	}
	tc, ok := got.Messages[0].Content.(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("消息内容类型 %T", got.Messages[0].Content)
	}
	if !strings.Contains(tc.Text, "14 天") {
		t.Fatalf("参数未代入: %s", tc.Text)
	}
}

// 无 scope 时提示也不注册
func TestPromptsHiddenWithoutScope(t *testing.T) {
	cs := newProtocolSession(t, Config{Scopes: []string{"deploy:read"}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Prompts) != 0 {
		t.Fatalf("无 scope 时不应有提示，got %d", len(list.Prompts))
	}
}
