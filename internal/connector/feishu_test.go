package connector

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockCall struct {
	args []string
}

type mockCLIRunner struct {
	mu      sync.Mutex
	binPath string
	lookErr error
	handler func(ctx context.Context, args []string) ([]byte, []byte, error)
	calls   []mockCall
}

func (m *mockCLIRunner) LookPath() (string, error) {
	if m.lookErr != nil {
		return "", m.lookErr
	}
	if m.binPath == "" {
		return "/opt/homebrew/bin/lark-cli", nil
	}
	return m.binPath, nil
}

func (m *mockCLIRunner) Run(ctx context.Context, _ string, args ...string) ([]byte, []byte, error) {
	m.mu.Lock()
	m.calls = append(m.calls, mockCall{args: append([]string(nil), args...)})
	h := m.handler
	m.mu.Unlock()
	if h == nil {
		return nil, nil, nil
	}
	return h(ctx, args)
}

func TestRegistryListsFeishuAndNotionOnly(t *testing.T) {
	runner := &mockCLIRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			return []byte(`{
				"appId": "cli_test123",
				"brand": "feishu",
				"identities": {
					"user": {
						"status": "ready",
						"available": true,
						"openId": "ou_123",
						"userName": "测试用户",
						"scope": "wiki:space:read docx:document:readonly drive:file:download search:docs:read"
					}
				}
			}`), nil, nil
		},
	}
	reg := NewRegistry(NewFeishuClient(runner))
	defer reg.Close()

	list := reg.List(context.Background())
	if len(list) != 2 {
		t.Fatalf("expected exactly 2 connectors (feishu + notion), got %d", len(list))
	}
	if list[0].ID != "feishu" || !list[0].Available || list[0].State != FeishuStateConnected || list[0].AccountName != "测试用户" {
		t.Fatalf("unexpected feishu connector info: %+v", list[0])
	}
	if list[1].ID != "notion" || list[1].Available || !list[1].Planned || list[1].State != "planned" {
		t.Fatalf("unexpected notion connector info: %+v", list[1])
	}
}

func TestFeishuStatusStatesAndMissingScopes(t *testing.T) {
	// 1. Not installed
	notInstalled := NewFeishuClient(&mockCLIRunner{lookErr: ErrCLINotInstalled})
	defer notInstalled.Close()
	st := notInstalled.Status(context.Background())
	if st.State != FeishuStateNotInstalled || st.Installed || st.InstallCommand == "" {
		t.Fatalf("expected not_installed status, got %+v", st)
	}

	// 2. Logged in with needs_refresh + missing search scope
	partial := NewFeishuClient(&mockCLIRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) {
			return []byte(`{
				"appId": "cli_aa035b2e19f8dbdf",
				"brand": "feishu",
				"identities": {
					"user": {
						"status": "needs_refresh",
						"available": true,
						"openId": "ou_abc",
						"userName": "陆",
						"scope": "wiki:wiki:readonly docx:document:readonly drive:drive:readonly"
					}
				}
			}`), nil, nil
		},
	})
	defer partial.Close()
	st = partial.Status(context.Background())
	if st.State != FeishuStateConnected || !st.LoggedIn || st.AccountName != "陆" {
		t.Fatalf("expected connected status on needs_refresh, got %+v", st)
	}
	if len(st.MissingScopes) != 1 || st.MissingScopes[0] != "search:docs:read" {
		t.Fatalf("expected missing search:docs:read scope, got %v", st.MissingScopes)
	}

	// 3. Logged out
	loggedOut := NewFeishuClient(&mockCLIRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) {
			return []byte(`{
				"appId": "cli_aa035b2e19f8dbdf",
				"identities": {
					"user": {
						"status": "not_logged_in",
						"available": false
					}
				}
			}`), nil, nil
		},
	})
	defer loggedOut.Close()
	st = loggedOut.Status(context.Background())
	if st.State != FeishuStateLoggedOut || !st.Installed || st.LoggedIn {
		t.Fatalf("expected logged_out status, got %+v", st)
	}
}

func TestFeishuLoginAndLogoutFlow(t *testing.T) {
	pollDone := make(chan struct{})
	runner := &mockCLIRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "auth login") && strings.Contains(joined, "--no-wait"):
				return []byte(`{
					"verification_uri_complete": "https://open.feishu.cn/page/cli?user_code=PB8K-492M",
					"user_code": "PB8K-492M",
					"device_code": "dev_secret_123",
					"expires_in": 120
				}`), nil, nil
			case strings.Contains(joined, "auth login") && strings.Contains(joined, "--device-code"):
				defer close(pollDone)
				return []byte(`{"ok": true}`), nil, nil
			case strings.Contains(joined, "auth logout"):
				return []byte(`{"loggedOut": true}`), nil, nil
			default:
				return []byte(`{}`), nil, nil
			}
		},
	}

	client := NewFeishuClient(runner)
	defer client.Close()

	sess, err := client.StartLogin(context.Background())
	if err != nil {
		t.Fatalf("StartLogin failed: %v", err)
	}
	if sess.AuthURL != "https://open.feishu.cn/page/cli?user_code=PB8K-492M" || sess.UserCode != "PB8K-492M" {
		t.Fatalf("unexpected login session: %+v", sess)
	}

	select {
	case <-pollDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("background device-code poll did not execute")
	}

	// Poll status until completed.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got := client.GetLoginSession(sess.SessionID)
		if got != nil && got.Status == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := client.GetLoginSession(sess.SessionID); got == nil || got.Status != "completed" {
		t.Fatalf("expected completed login session, got %+v", got)
	}

	if err := client.Logout(context.Background()); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if got := client.GetLoginSession(sess.SessionID); got != nil {
		t.Fatalf("expected login sessions cleared on logout")
	}
}

func TestFeishuSpacesNodesAndSearch(t *testing.T) {
	runner := &mockCLIRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "wiki +space-list"):
				return []byte(`{
					"ok": true,
					"data": {
						"spaces": [
							{"space_id": "sp-arch", "name": "研发架构文档", "space_type": "team"}
						]
					}
				}`), nil, nil
			case strings.Contains(joined, "wiki spaces get"):
				return []byte(`{
					"ok": true,
					"data": {
						"space": {"space_id": "sp-my", "name": "My Document Library", "space_type": "my_library"}
					}
				}`), nil, nil
			case strings.Contains(joined, "wiki +node-list") && !strings.Contains(joined, "--parent-node-token"):
				// Intentionally include non-JSON leading banner like real lark-cli v1.0.65.
				return []byte("Found 1 node(s)\n" + `{
					"ok": true,
					"data": {
						"nodes": [
							{"space_id": "sp-arch", "node_token": "wikcnRoot1", "obj_token": "doxcnRoot1", "obj_type": "docx", "title": "架构总览", "has_child": true}
						]
					}
				}`), nil, nil
			case strings.Contains(joined, "wiki +node-list") && strings.Contains(joined, "--parent-node-token wikcnRoot1"):
				return []byte(`{
					"ok": true,
					"data": {
						"nodes": [
							{"space_id": "sp-arch", "node_token": "wikcnChild1", "obj_token": "doxcnChild1", "obj_type": "docx", "title": "FTS5 检索细则", "has_child": false}
						]
					}
				}`), nil, nil
			case strings.Contains(joined, "docs +search"):
				return []byte(`{
					"ok": true,
					"data": {
						"results": [
							{
								"entity_type": "WIKI",
								"title_highlighted": "SQLite <h>FTS5</h> 调优笔记",
								"summary_highlighted": "使用 <h>FTS5</h> 实现毫秒检索",
								"result_meta": {
									"token": "wikcnSearch1",
									"doc_types": "DOCX",
									"url": "https://demo.feishu.cn/wiki/wikcnSearch1",
									"update_time_iso": "2026-12-31T22:41:34+08:00",
									"icon_info": "{\"token\":\"doxcnSearch1\",\"version\":7}"
								}
							}
						]
					}
				}`), nil, nil
			default:
				return nil, nil, errors.New("unexpected args: " + joined)
			}
		},
	}

	client := NewFeishuClient(runner)
	defer client.Close()

	spaces, err := client.ListSpaces(context.Background())
	if err != nil {
		t.Fatalf("ListSpaces failed: %v", err)
	}
	if len(spaces) != 2 || spaces[0].Name != "我的文档库" || spaces[1].SpaceID != "sp-arch" {
		t.Fatalf("unexpected spaces: %+v", spaces)
	}

	nodes, err := client.ListSpaceNodes(context.Background(), "sp-arch", "")
	if err != nil {
		t.Fatalf("ListSpaceNodes failed: %v", err)
	}
	if len(nodes) != 2 || nodes[0].NodeToken != "wikcnRoot1" || nodes[1].NodeToken != "wikcnChild1" {
		t.Fatalf("expected BFS to include root and child nodes, got %+v", nodes)
	}
	if nodes[0].SourceURI != "feishu://wiki/wikcnRoot1" {
		t.Fatalf("unexpected source_uri: %q", nodes[0].SourceURI)
	}

	hits, err := client.SearchDocs(context.Background(), "FTS5")
	if err != nil {
		t.Fatalf("SearchDocs failed: %v", err)
	}
	if len(hits) != 1 || hits[0].Title != "SQLite FTS5 调优笔记" || hits[0].ObjToken != "doxcnSearch1" || hits[0].WebURL != "https://demo.feishu.cn/wiki/wikcnSearch1" {
		t.Fatalf("unexpected search hits: %+v", hits)
	}
}

func TestFeishuFetchDocLocalizesEmbeddedImages(t *testing.T) {
	assetDir := filepath.Join(t.TempDir(), "assets")
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}

	runner := &mockCLIRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "docs +fetch"):
				return []byte(`{
					"ok": true,
					"data": {
						"document": {
							"document_id": "doxcnImgDoc",
							"revision_id": 12,
							"content": "# 架构图文档\n\n![系统架构](https://feishu.cn/file/ImgTokenABC123)\n\n正文结束。"
						}
					}
				}`), nil, nil
			case strings.Contains(joined, "docs +media-download"):
				// Find --output argument and write a mock PNG file with auto-detected extension.
				var outPath string
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--output" {
						outPath = args[i+1]
					}
				}
				saved := outPath + ".png"
				if err := os.WriteFile(saved, pngMagic, 0o644); err != nil {
					return nil, nil, err
				}
				return []byte(`{"ok":true,"data":{"saved_path":"` + filepath.ToSlash(saved) + `"}}`), nil, nil
			default:
				return nil, nil, errors.New("unexpected command: " + joined)
			}
		},
	}

	client := NewFeishuClient(runner)
	defer client.Close()

	doc, err := client.FetchDoc(context.Background(), "wikcnImgDoc", assetDir, "/api/kbs/kb1/docs/doc1/assets")
	if err != nil {
		t.Fatalf("FetchDoc failed: %v", err)
	}
	if doc.RevisionID != 12 || doc.DocumentID != "doxcnImgDoc" {
		t.Fatalf("unexpected doc metadata: %+v", doc)
	}
	if len(doc.DownloadedFiles) != 1 || doc.DownloadedFiles[0] != "feishu_img_01.png" {
		t.Fatalf("expected downloaded feishu_img_01.png, got %v", doc.DownloadedFiles)
	}
	if !strings.Contains(doc.Markdown, "![系统架构](/api/kbs/kb1/docs/doc1/assets/feishu_img_01.png)") {
		t.Fatalf("expected rewritten local asset URL, got:\n%s", doc.Markdown)
	}
	if _, err := os.Stat(filepath.Join(assetDir, "feishu_img_01.png")); err != nil {
		t.Fatalf("expected image file written to assetDir: %v", err)
	}
}

func TestFeishuScopePermissionErrorDiagnostic(t *testing.T) {
	runner := &mockCLIRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) {
			return []byte(`{
				"ok": false,
				"error": {
					"code": 99991672,
					"message": "Access denied. Missing required scope.",
					"permission_violations": ["wiki:wiki:readonly", "search:docs:read"]
				}
			}`), nil, errors.New("exit status 1")
		},
	}
	client := NewFeishuClient(runner)
	defer client.Close()

	_, err := client.SearchDocs(context.Background(), "roadmap")
	if err == nil {
		t.Fatalf("expected permission error")
	}
	if !strings.Contains(err.Error(), "wiki:wiki:readonly") || !strings.Contains(err.Error(), "search:docs:read") {
		t.Fatalf("expected clear missing scope hint, got: %v", err)
	}
}
