package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"payabase/internal/config"
	"payabase/internal/connector"
	"payabase/internal/db"
)

type fakeFeishuRunner struct {
	mu       sync.Mutex
	loggedIn bool
	revision int
	markdown string
}

func (f *fakeFeishuRunner) LookPath() (string, error) {
	return "/opt/homebrew/bin/lark-cli", nil
}

func (f *fakeFeishuRunner) Run(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	joined := strings.Join(args, " ")

	switch {
	case strings.Contains(joined, "auth status"):
		if !f.loggedIn {
			return []byte(`{"appId":"cli_test","identities":{"user":{"status":"not_logged_in","available":false}}}`), nil, nil
		}
		return []byte(`{"appId":"cli_test","brand":"feishu","identities":{"user":{"status":"ready","available":true,"userName":"陆","openId":"ou_1","scope":"wiki:space:read docx:document:readonly drive:file:download search:docs:read"}}}`), nil, nil
	case strings.Contains(joined, "auth login") && strings.Contains(joined, "--no-wait"):
		return []byte(`{"verification_uri_complete":"https://open.feishu.cn/page/cli?user_code=TEST-001","user_code":"TEST-001","device_code":"dev-1","expires_in":120}`), nil, nil
	case strings.Contains(joined, "auth login") && strings.Contains(joined, "--device-code"):
		f.loggedIn = true
		return []byte(`{"ok":true}`), nil, nil
	case strings.Contains(joined, "auth logout"):
		f.loggedIn = false
		return []byte(`{"loggedOut":true}`), nil, nil
	case strings.Contains(joined, "wiki +space-list"):
		return []byte(`{"ok":true,"data":{"spaces":[{"space_id":"sp-1","name":"研发架构文档","space_type":"team"}]}}`), nil, nil
	case strings.Contains(joined, "wiki spaces get"):
		return []byte(`{"ok":false}`), nil, os.ErrNotExist
	case strings.Contains(joined, "wiki +node-list"):
		return []byte(`{"ok":true,"data":{"nodes":[{"space_id":"sp-1","node_token":"wikcnDoc1","obj_token":"doxcnDoc1","obj_type":"docx","title":"飞书连接器架构","has_child":false,"url":"https://demo.feishu.cn/wiki/wikcnDoc1"}]}}`), nil, nil
	case strings.Contains(joined, "docs +search"):
		return []byte(`{"ok":true,"data":{"results":[{"entity_type":"WIKI","title_highlighted":"飞书<h>连接器</h>架构","result_meta":{"token":"wikcnDoc1","doc_types":"DOCX","url":"https://demo.feishu.cn/wiki/wikcnDoc1","icon_info":"{\"token\":\"doxcnDoc1\",\"version\":2}"}}]}}`), nil, nil
	case strings.Contains(joined, "docs +fetch"):
		resp := map[string]any{
			"ok": true,
			"data": map[string]any{
				"document": map[string]any{
					"document_id": "doxcnDoc1",
					"revision_id": f.revision,
					"content":     f.markdown,
				},
			},
		}
		b, _ := json.Marshal(resp)
		return b, nil, nil
	case strings.Contains(joined, "docs +media-download"):
		var outPath string
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--output" {
				outPath = args[i+1]
			}
		}
		saved := outPath + ".png"
		_ = os.WriteFile(saved, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o644)
		return []byte(`{"ok":true,"data":{"saved_path":"` + filepath.ToSlash(saved) + `"}}`), nil, nil
	default:
		return []byte(`{"ok":true}`), nil, nil
	}
}

func TestConnectorEndpointsImportSearchAndIncrementalSync(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	kb := &db.KnowledgeBase{ID: "kb-feishu", Name: "Feishu Test KB"}
	if err := store.CreateKB(context.Background(), kb); err != nil {
		t.Fatalf("create kb: %v", err)
	}

	runner := &fakeFeishuRunner{
		loggedIn: true,
		revision: 1,
		markdown: "# 飞书连接器架构\n\n![架构图](https://feishu.cn/file/ImgTok99)\n\n第一版：支持按需导入并写入 SQLite FTS5。",
	}
	cfg := &config.Config{
		FilesDir:      t.TempDir(),
		MaxUploadSize: 20 << 20,
	}
	srv := New(cfg, store, nil, WithConnectorRegistry(connector.NewRegistry(connector.NewFeishuClient(runner))))
	defer srv.Close()

	h := srv.Handler()

	// 1. GET /api/connectors
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/connectors", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/connectors status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"feishu"`) || !strings.Contains(rec.Body.String(), `"notion"`) {
		t.Fatalf("unexpected connectors list: %s", rec.Body.String())
	}

	// 2. GET /api/connectors/feishu/status
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/connectors/feishu/status", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connected"`) {
		t.Fatalf("GET status failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. GET /api/connectors/feishu/spaces
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/connectors/feishu/spaces", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "研发架构文档") {
		t.Fatalf("GET spaces failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/kbs/{kb_id}/import/feishu
	importBody := `{"items":[{"node_token":"wikcnDoc1","obj_token":"doxcnDoc1","obj_type":"DOCX","title":"飞书连接器架构","space_id":"sp-1","space_name":"研发架构文档","web_url":"https://demo.feishu.cn/wiki/wikcnDoc1"}]}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/kbs/kb-feishu/import/feishu", bytes.NewBufferString(importBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", rec.Code, rec.Body.String())
	}
	var impResp struct {
		Data struct {
			Imported int `json:"imported"`
			Updated  int `json:"updated"`
			Failed   int `json:"failed"`
			Items    []struct {
				Status     string       `json:"status"`
				AssetCount int          `json:"asset_count"`
				Document   *db.Document `json:"document"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &impResp); err != nil {
		t.Fatalf("unmarshal import response: %v", err)
	}
	if impResp.Data.Imported != 1 || impResp.Data.Failed != 0 || len(impResp.Data.Items) != 1 || impResp.Data.Items[0].Document == nil {
		t.Fatalf("unexpected import response: %s", rec.Body.String())
	}
	docID := impResp.Data.Items[0].Document.ID
	if impResp.Data.Items[0].AssetCount != 1 {
		t.Fatalf("expected 1 localized image asset, got %d", impResp.Data.Items[0].AssetCount)
	}

	// Verify localized image is served via GET /api/kbs/{kb_id}/docs/{doc_id}/assets/feishu_img_01.png
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/kbs/kb-feishu/docs/"+docID+"/assets/feishu_img_01.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected localized feishu image to be served as image/png, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Verify FTS5 indexes the imported Feishu document.
	hits, err := store.SearchSections(context.Background(), "kb-feishu", "", "按需导入", 5)
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected FTS5 search hit for imported feishu doc, got len=%d err=%v", len(hits), err)
	}

	// 5. GET /api/connectors/feishu/spaces/sp-1/nodes?kb_id=kb-feishu -> imported=true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/connectors/feishu/spaces/sp-1/nodes?kb_id=kb-feishu", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":true`) {
		t.Fatalf("expected imported=true annotation on space nodes, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. GET /api/connectors/feishu/search?q=连接器&kb_id=kb-feishu -> has_update=true (version 2 > rev 1)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/connectors/feishu/search?q=%E8%BF%9E%E6%8E%A5%E5%99%A8&kb_id=kb-feishu", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"has_update":true`) {
		t.Fatalf("expected has_update=true on search result, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. POST /api/kbs/{kb_id}/docs/{doc_id}/sync when revision_id unchanged -> unchanged=true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/kbs/kb-feishu/docs/"+docID+"/sync", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unchanged":true`) {
		t.Fatalf("expected unchanged=true on matching revision, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. Bump remote revision to 2 and sync -> unchanged=false and FTS5 updated
	runner.mu.Lock()
	runner.revision = 2
	runner.markdown = "# 飞书连接器架构\n\n第二版：新增毫秒级增量版本比对能力。"
	runner.mu.Unlock()

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/kbs/kb-feishu/docs/"+docID+"/sync", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unchanged":false`) {
		t.Fatalf("expected unchanged=false on new revision, got %d %s", rec.Code, rec.Body.String())
	}
	hitsV2, err := store.SearchSections(context.Background(), "kb-feishu", "", "毫秒级增量版本比对", 5)
	if err != nil || len(hitsV2) == 0 {
		t.Fatalf("expected FTS5 search hit after sync, got len=%d err=%v", len(hitsV2), err)
	}

	// 9. Logout & Login endpoints
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/connectors/feishu/logout", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"logged_out":true`) {
		t.Fatalf("logout failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/connectors/feishu/login", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "https://open.feishu.cn/page/cli?user_code=TEST-001") {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
}
