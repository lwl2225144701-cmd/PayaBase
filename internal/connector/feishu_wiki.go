package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxWikiWalkDepth    = 3
	maxWikiWalkNodes    = 150
	maxWikiWalkRequests = 20
	maxFeishuImages     = 32
)

// FeishuSpace represents one Feishu Wiki knowledge space accessible to the user.
type FeishuSpace struct {
	SpaceID     string `json:"space_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	SpaceType   string `json:"space_type,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
}

// FeishuNode represents a document node inside a Wiki space or a cross-space search result.
type FeishuNode struct {
	NodeToken       string `json:"node_token"`
	ObjToken        string `json:"obj_token,omitempty"`
	ObjType         string `json:"obj_type"`
	Title           string `json:"title"`
	SpaceID         string `json:"space_id,omitempty"`
	SpaceName       string `json:"space_name,omitempty"`
	ParentNodeToken string `json:"parent_node_token,omitempty"`
	HasChild        bool   `json:"has_child,omitempty"`
	WebURL          string `json:"web_url,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
	Summary         string `json:"summary,omitempty"`
	SourceURI       string `json:"source_uri"`
	RevisionID      int    `json:"revision_id,omitempty"`
	Imported        bool   `json:"imported"`
	HasUpdate       bool   `json:"has_update"`
	LocalDocID      string `json:"local_doc_id,omitempty"`
	LocalRevisionID int    `json:"local_revision_id,omitempty"`
}

// FeishuSourceMeta is stored inside documents.source_meta_json for Feishu-imported docs.
type FeishuSourceMeta struct {
	SpaceID    string `json:"space_id,omitempty"`
	SpaceName  string `json:"space_name,omitempty"`
	NodeToken  string `json:"node_token,omitempty"`
	ObjToken   string `json:"obj_token,omitempty"`
	ObjType    string `json:"obj_type,omitempty"`
	WebURL     string `json:"web_url,omitempty"`
	RevisionID int    `json:"revision_id,omitempty"`
	SyncedAt   string `json:"synced_at,omitempty"`
}

// FeishuFetchedDoc holds the Markdown content, revision metadata, and localized image assets.
type FeishuFetchedDoc struct {
	Title           string
	DocumentID      string
	RevisionID      int
	Markdown        string
	DownloadedFiles []string
}

// BuildFeishuSourceURI produces a canonical stable source_uri for deduplication and sync.
func BuildFeishuSourceURI(entityType, nodeToken, objToken string) string {
	nodeToken = strings.TrimSpace(nodeToken)
	objToken = strings.TrimSpace(objToken)
	et := strings.ToLower(strings.TrimSpace(entityType))
	if nodeToken != "" && (et == "" || et == "wiki" || et == "origin" || et == "shortcut") {
		return "feishu://wiki/" + nodeToken
	}
	if objToken != "" {
		return "feishu://docx/" + objToken
	}
	if nodeToken != "" {
		return "feishu://docx/" + nodeToken
	}
	return ""
}

// ParseFeishuSourceMeta decodes documents.source_meta_json safely.
func ParseFeishuSourceMeta(raw string) FeishuSourceMeta {
	var meta FeishuSourceMeta
	if strings.TrimSpace(raw) == "" {
		return meta
	}
	_ = json.Unmarshal([]byte(raw), &meta)
	return meta
}

// ListSpaces retrieves all Wiki spaces accessible to the logged-in user (including personal my_library when available).
func (c *FeishuClient) ListSpaces(ctx context.Context) ([]FeishuSpace, error) {
	stdout, stderr, err := c.runCLI(ctx, defaultAPITimeout, "wiki", "+space-list", "--as", "user", "--page-all", "--format", "json")
	if err != nil {
		return nil, wrapFeishuCLIError(stdout, stderr, err)
	}

	spaces, err := parseSpaceListOutput(stdout)
	if err != nil {
		return nil, err
	}

	// Best-effort: resolve personal my_library (which wiki/v2/spaces does not return by default).
	if personal, pErr := c.getPersonalLibrarySpace(ctx); pErr == nil && personal != nil {
		exists := false
		for _, sp := range spaces {
			if sp.SpaceID == personal.SpaceID {
				exists = true
				break
			}
		}
		if !exists {
			spaces = append([]FeishuSpace{*personal}, spaces...)
		}
	}

	return spaces, nil
}

func (c *FeishuClient) getPersonalLibrarySpace(ctx context.Context) (*FeishuSpace, error) {
	stdout, _, err := c.runCLI(ctx, 10*time.Second,
		"wiki", "spaces", "get", "--as", "user", "--params", `{"space_id":"my_library"}`, "--format", "json",
	)
	if err != nil {
		return nil, err
	}
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		return nil, errors.New("empty personal library response")
	}
	var env struct {
		OK   *bool `json:"ok"`
		Data struct {
			Space struct {
				SpaceID     string `json:"space_id"`
				Name        string `json:"name"`
				Description string `json:"description"`
				SpaceType   string `json:"space_type"`
				Visibility  string `json:"visibility"`
			} `json:"space"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, err
	}
	sp := env.Data.Space
	if strings.TrimSpace(sp.SpaceID) == "" {
		return nil, errors.New("missing space_id")
	}
	name := strings.TrimSpace(sp.Name)
	if name == "" || strings.EqualFold(name, "My Document Library") {
		name = "我的文档库"
	}
	return &FeishuSpace{
		SpaceID:     sp.SpaceID,
		Name:        name,
		Description: sp.Description,
		SpaceType:   sp.SpaceType,
		Visibility:  sp.Visibility,
	}, nil
}

func parseSpaceListOutput(stdout []byte) ([]FeishuSpace, error) {
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		return nil, errors.New("飞书知识空间列表响应为空")
	}
	var env struct {
		OK   *bool `json:"ok"`
		Data struct {
			Spaces []FeishuSpace `json:"spaces"`
			Items  []FeishuSpace `json:"items"`
		} `json:"data"`
		Spaces []FeishuSpace `json:"spaces"`
		Items  []FeishuSpace `json:"items"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("解析飞书知识空间列表失败：%w", err)
	}
	if env.OK != nil && !*env.OK {
		return nil, wrapFeishuCLIError(stdout, nil, errors.New("list spaces failed"))
	}
	list := env.Data.Spaces
	if len(list) == 0 {
		list = env.Data.Items
	}
	if len(list) == 0 {
		list = env.Spaces
	}
	if len(list) == 0 {
		list = env.Items
	}
	if list == nil {
		list = []FeishuSpace{}
	}
	return list, nil
}

// ListSpaceNodes lists document nodes under a Wiki space (optionally under parentNodeToken).
// When parentNodeToken is empty, it walks nested sub-nodes up to a safe bound so documents
// organized in sub-pages are directly selectable in the flat import list.
func (c *FeishuClient) ListSpaceNodes(ctx context.Context, spaceID, parentNodeToken string) ([]FeishuNode, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil, errors.New("space_id 不能为空")
	}

	rootNodes, err := c.fetchNodesPage(ctx, spaceID, strings.TrimSpace(parentNodeToken))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(parentNodeToken) != "" {
		return rootNodes, nil
	}

	// Bounded BFS to surface child docs inside folder/parent nodes.
	type queueItem struct {
		token string
		depth int
	}
	all := make([]FeishuNode, 0, len(rootNodes))
	seen := make(map[string]struct{}, len(rootNodes))
	queue := make([]queueItem, 0)

	addNodes := func(nodes []FeishuNode, depth int) {
		for _, n := range nodes {
			if n.NodeToken != "" {
				if _, dup := seen[n.NodeToken]; dup {
					continue
				}
				seen[n.NodeToken] = struct{}{}
			}
			all = append(all, n)
			if n.HasChild && depth < maxWikiWalkDepth && n.NodeToken != "" {
				queue = append(queue, queueItem{token: n.NodeToken, depth: depth + 1})
			}
		}
	}

	addNodes(rootNodes, 1)
	requests := 0
	for len(queue) > 0 && len(all) < maxWikiWalkNodes && requests < maxWikiWalkRequests {
		cur := queue[0]
		queue = queue[1:]
		requests++
		children, childErr := c.fetchNodesPage(ctx, spaceID, cur.token)
		if childErr != nil {
			// Skip unreadable child subtree without failing the space listing.
			continue
		}
		addNodes(children, cur.depth)
	}

	return all, nil
}

func (c *FeishuClient) fetchNodesPage(ctx context.Context, spaceID, parentNodeToken string) ([]FeishuNode, error) {
	args := []string{"wiki", "+node-list", "--as", "user", "--space-id", spaceID, "--page-all", "--format", "json"}
	if parentNodeToken != "" {
		args = append(args, "--parent-node-token", parentNodeToken)
	}
	stdout, stderr, err := c.runCLI(ctx, defaultAPITimeout, args...)
	if err != nil {
		return nil, wrapFeishuCLIError(stdout, stderr, err)
	}
	return parseNodeListOutput(stdout, spaceID)
}

type rawWikiNode struct {
	SpaceID         string `json:"space_id"`
	NodeToken       string `json:"node_token"`
	ObjToken        string `json:"obj_token"`
	ObjType         string `json:"obj_type"`
	ParentNodeToken string `json:"parent_node_token"`
	NodeType        string `json:"node_type"`
	Title           string `json:"title"`
	HasChild        bool   `json:"has_child"`
	ObjEditTime     string `json:"obj_edit_time"`
	ObjCreateTime   string `json:"obj_create_time"`
	URL             string `json:"url"`
}

func parseNodeListOutput(stdout []byte, spaceID string) ([]FeishuNode, error) {
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		return nil, errors.New("飞书知识空间节点响应为空")
	}
	var env struct {
		OK   *bool `json:"ok"`
		Data struct {
			Nodes []rawWikiNode `json:"nodes"`
			Items []rawWikiNode `json:"items"`
		} `json:"data"`
		Nodes []rawWikiNode `json:"nodes"`
		Items []rawWikiNode `json:"items"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("解析飞书节点列表失败：%w", err)
	}
	if env.OK != nil && !*env.OK {
		return nil, wrapFeishuCLIError(stdout, nil, errors.New("list nodes failed"))
	}
	rawNodes := env.Data.Nodes
	if len(rawNodes) == 0 {
		rawNodes = env.Data.Items
	}
	if len(rawNodes) == 0 {
		rawNodes = env.Nodes
	}
	if len(rawNodes) == 0 {
		rawNodes = env.Items
	}

	out := make([]FeishuNode, 0, len(rawNodes))
	for _, r := range rawNodes {
		spID := firstNonEmpty(r.SpaceID, spaceID)
		webURL := strings.TrimSpace(r.URL)
		if webURL == "" && r.NodeToken != "" {
			webURL = "https://feishu.cn/wiki/" + r.NodeToken
		}
		updatedAt := formatFeishuTimestamp(firstNonEmpty(r.ObjEditTime, r.ObjCreateTime))
		objType := strings.ToUpper(firstNonEmpty(r.ObjType, "WIKI"))
		out = append(out, FeishuNode{
			NodeToken:       r.NodeToken,
			ObjToken:        r.ObjToken,
			ObjType:         objType,
			Title:           firstNonEmpty(r.Title, "未命名文档"),
			SpaceID:         spID,
			ParentNodeToken: r.ParentNodeToken,
			HasChild:        r.HasChild,
			WebURL:          webURL,
			UpdatedAt:       updatedAt,
			SourceURI:       BuildFeishuSourceURI("wiki", r.NodeToken, r.ObjToken),
		})
	}
	return out, nil
}

// SearchDocs executes cross-space Feishu search via `lark-cli docs +search --query "<q>" --format json`.
func (c *FeishuClient) SearchDocs(ctx context.Context, query string) ([]FeishuNode, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []FeishuNode{}, nil
	}
	stdout, stderr, err := c.runCLI(ctx, defaultAPITimeout,
		"docs", "+search", "--as", "user", "--query", query, "--page-size", "20", "--format", "json",
	)
	if err != nil {
		return nil, wrapFeishuCLIError(stdout, stderr, err)
	}
	return parseSearchDocsOutput(stdout)
}

var highlightTagRe = regexp.MustCompile(`</?h>`)

func stripHighlightTags(s string) string {
	return strings.TrimSpace(highlightTagRe.ReplaceAllString(s, ""))
}

func parseSearchDocsOutput(stdout []byte) ([]FeishuNode, error) {
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		return nil, errors.New("飞书搜索响应为空")
	}
	var env struct {
		OK   *bool `json:"ok"`
		Data struct {
			Results []struct {
				EntityType         string `json:"entity_type"`
				TitleHighlighted   string `json:"title_highlighted"`
				SummaryHighlighted string `json:"summary_highlighted"`
				Title              string `json:"title"`
				Token              string `json:"token"`
				URL                string `json:"url"`
				ResultMeta         struct {
					Token         string `json:"token"`
					DocTypes      string `json:"doc_types"`
					URL           string `json:"url"`
					UpdateTime    int64  `json:"update_time"`
					UpdateTimeISO string `json:"update_time_iso"`
					CreateTime    int64  `json:"create_time"`
					CreateTimeISO string `json:"create_time_iso"`
					OwnerName     string `json:"owner_name"`
					EditUserName  string `json:"edit_user_name"`
					IconInfo      string `json:"icon_info"`
					SpaceID       string `json:"space_id"`
					SpaceName     string `json:"space_name"`
				} `json:"result_meta"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("解析飞书搜索结果失败：%w", err)
	}
	if env.OK != nil && !*env.OK {
		return nil, wrapFeishuCLIError(stdout, nil, errors.New("search docs failed"))
	}

	out := make([]FeishuNode, 0, len(env.Data.Results))
	for _, item := range env.Data.Results {
		meta := item.ResultMeta
		token := firstNonEmpty(meta.Token, item.Token)
		if token == "" {
			continue
		}

		title := firstNonEmpty(stripHighlightTags(item.TitleHighlighted), strings.TrimSpace(item.Title), "未命名文档")
		summary := stripHighlightTags(item.SummaryHighlighted)
		webURL := firstNonEmpty(meta.URL, item.URL)

		// Extract underlying obj_token & version from icon_info JSON when present.
		var objToken string
		var revHint int
		if strings.TrimSpace(meta.IconInfo) != "" {
			var iconInfo struct {
				Token   string `json:"token"`
				Version int    `json:"version"`
			}
			if json.Unmarshal([]byte(meta.IconInfo), &iconInfo) == nil {
				objToken = strings.TrimSpace(iconInfo.Token)
				revHint = iconInfo.Version
			}
		}

		entityType := strings.ToUpper(strings.TrimSpace(item.EntityType))
		docType := strings.ToUpper(firstNonEmpty(meta.DocTypes, entityType, "DOCX"))
		isWiki := entityType == "WIKI" || strings.Contains(webURL, "/wiki/")

		var nodeToken string
		if isWiki {
			nodeToken = token
			if webURL == "" {
				webURL = "https://feishu.cn/wiki/" + nodeToken
			}
		} else {
			if objToken == "" {
				objToken = token
			}
			nodeToken = token
			if webURL == "" {
				webURL = "https://feishu.cn/docx/" + objToken
			}
		}

		sourceURI := BuildFeishuSourceURI(
			map[bool]string{true: "wiki", false: "docx"}[isWiki],
			nodeToken,
			objToken,
		)
		updatedAt := firstNonEmpty(meta.UpdateTimeISO, meta.CreateTimeISO)
		if updatedAt == "" && meta.UpdateTime > 0 {
			updatedAt = time.Unix(meta.UpdateTime, 0).UTC().Format(time.RFC3339)
		}

		out = append(out, FeishuNode{
			NodeToken:  nodeToken,
			ObjToken:   objToken,
			ObjType:    docType,
			Title:      title,
			SpaceID:    meta.SpaceID,
			SpaceName:  firstNonEmpty(meta.SpaceName, map[bool]string{true: "飞书知识库", false: "云文档"}[isWiki]),
			WebURL:     webURL,
			UpdatedAt:  updatedAt,
			Summary:    summary,
			SourceURI:  sourceURI,
			RevisionID: revHint,
		})
	}
	return out, nil
}

// FetchDoc retrieves a Feishu document's Markdown & revision_id via
// `lark-cli docs +fetch --api-version v2 --doc "<token>" --doc-format markdown --format json`,
// optionally downloading embedded Feishu images into assetDir and rewriting URLs to assetURLPrefix.
func (c *FeishuClient) FetchDoc(ctx context.Context, token, assetDir, assetURLPrefix string) (*FeishuFetchedDoc, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("文档 token 不能为空")
	}

	stdout, stderr, err := c.runCLI(ctx, defaultFetchTimeout,
		"docs", "+fetch", "--as", "user", "--api-version", "v2", "--doc", token, "--doc-format", "markdown", "--format", "json",
	)
	if err != nil {
		// Backward/forward compatibility: if a CLI version rejects --api-version, retry once without it.
		combined := strings.ToLower(string(stdout) + "\n" + string(stderr))
		if strings.Contains(combined, "unknown flag") && strings.Contains(combined, "api-version") {
			stdout, stderr, err = c.runCLI(ctx, defaultFetchTimeout,
				"docs", "+fetch", "--as", "user", "--doc", token, "--doc-format", "markdown", "--format", "json",
			)
		}
	}
	if err != nil {
		return nil, wrapFeishuCLIError(stdout, stderr, err)
	}

	fetched, err := parseFetchDocOutput(stdout)
	if err != nil {
		return nil, err
	}

	if assetDir != "" && assetURLPrefix != "" {
		rewritten, files := c.localizeMarkdownImages(ctx, fetched.Markdown, assetDir, assetURLPrefix)
		fetched.Markdown = rewritten
		fetched.DownloadedFiles = files
	}

	return fetched, nil
}

func parseFetchDocOutput(stdout []byte) (*FeishuFetchedDoc, error) {
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		return nil, errors.New("拉取飞书文档正文返回为空")
	}
	var env struct {
		OK   *bool `json:"ok"`
		Data struct {
			Document *struct {
				Content    string `json:"content"`
				Markdown   string `json:"markdown"`
				Title      string `json:"title"`
				DocumentID string `json:"document_id"`
				RevisionID int    `json:"revision_id"`
			} `json:"document"`
			Content    string `json:"content"`
			Markdown   string `json:"markdown"`
			Title      string `json:"title"`
			DocumentID string `json:"document_id"`
			RevisionID int    `json:"revision_id"`
		} `json:"data"`
		Content    string `json:"content"`
		Markdown   string `json:"markdown"`
		Title      string `json:"title"`
		DocumentID string `json:"document_id"`
		RevisionID int    `json:"revision_id"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return nil, fmt.Errorf("解析飞书文档正文失败：%w", err)
	}
	if env.OK != nil && !*env.OK {
		return nil, wrapFeishuCLIError(stdout, nil, errors.New("fetch doc failed"))
	}

	var md, title, docID string
	var rev int
	if env.Data.Document != nil {
		d := env.Data.Document
		md = firstNonEmpty(d.Content, d.Markdown)
		title = strings.TrimSpace(d.Title)
		docID = strings.TrimSpace(d.DocumentID)
		rev = d.RevisionID
	} else {
		md = firstNonEmpty(env.Data.Content, env.Data.Markdown, env.Content, env.Markdown)
		title = firstNonEmpty(env.Data.Title, env.Title)
		docID = firstNonEmpty(env.Data.DocumentID, env.DocumentID)
		rev = env.Data.RevisionID
		if rev == 0 {
			rev = env.RevisionID
		}
	}

	if strings.TrimSpace(md) == "" {
		return nil, errors.New("飞书文档正文为空或暂不支持该文档类型的 Markdown 导出")
	}

	return &FeishuFetchedDoc{
		Title:      title,
		DocumentID: docID,
		RevisionID: rev,
		Markdown:   md,
	}, nil
}

var (
	feishuMDImageRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	feishuMediaRe   = regexp.MustCompile(`(?i)(?:https?://[^/\s)]*(?:feishu\.cn|larksuite\.com|larkoffice\.com)/(?:file|open-apis/drive/v1/medias)/([A-Za-z0-9_-]+)|feishu://media/([A-Za-z0-9_-]+))`)
)

func extractFeishuImageToken(urlStr string) string {
	m := feishuMediaRe.FindStringSubmatch(strings.TrimSpace(urlStr))
	if len(m) == 0 {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

// localizeMarkdownImages downloads embedded Feishu media tokens into assetDir and rewrites
// the Markdown image URLs to <assetURLPrefix>/<filename>. Failures on individual images
// are tolerated so the document text still imports cleanly.
func (c *FeishuClient) localizeMarkdownImages(
	ctx context.Context,
	md string,
	assetDir string,
	assetURLPrefix string,
) (string, []string) {
	matches := feishuMDImageRe.FindAllStringSubmatch(md, -1)
	if len(matches) == 0 {
		return md, nil
	}

	urlToLocal := make(map[string]string)
	tokenToLocal := make(map[string]string)
	var downloaded []string
	prefix := strings.TrimRight(assetURLPrefix, "/")
	imgIdx := 0

	for _, m := range matches {
		if imgIdx >= maxFeishuImages {
			break
		}
		rawURL := strings.TrimSpace(m[2])
		if _, seen := urlToLocal[rawURL]; seen {
			continue
		}
		mediaToken := extractFeishuImageToken(rawURL)
		if mediaToken == "" {
			continue
		}
		if existing, ok := tokenToLocal[mediaToken]; ok {
			urlToLocal[rawURL] = existing
			continue
		}

		if err := os.MkdirAll(assetDir, 0o755); err != nil {
			break
		}
		imgIdx++
		baseName := fmt.Sprintf("feishu_img_%02d", imgIdx)
		targetPath := filepath.Join(assetDir, baseName)

		savedFile, err := c.downloadMediaToken(ctx, mediaToken, targetPath)
		if err != nil || savedFile == "" {
			continue
		}
		finalName := filepath.Base(savedFile)
		localURL := prefix + "/" + finalName
		tokenToLocal[mediaToken] = localURL
		urlToLocal[rawURL] = localURL
		downloaded = append(downloaded, finalName)
	}

	if len(urlToLocal) == 0 {
		return md, nil
	}

	rewritten := feishuMDImageRe.ReplaceAllStringFunc(md, func(full string) string {
		parts := feishuMDImageRe.FindStringSubmatch(full)
		if len(parts) < 3 {
			return full
		}
		if localURL, ok := urlToLocal[strings.TrimSpace(parts[2])]; ok {
			return fmt.Sprintf("![%s](%s)", parts[1], localURL)
		}
		return full
	})
	return rewritten, downloaded
}

func (c *FeishuClient) downloadMediaToken(ctx context.Context, mediaToken, targetPath string) (string, error) {
	stdout, _, err := c.runCLI(ctx, defaultAPITimeout,
		"docs", "+media-download", "--as", "user", "--token", mediaToken, "--output", targetPath, "--overwrite", "--format", "json",
	)
	if err != nil {
		return "", err
	}

	// Check JSON response for saved file path (since +media-download auto-appends extensions).
	if payload := extractJSONPayload(stdout); len(payload) > 0 {
		var env struct {
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal(payload, &env) == nil && env.Data != nil {
			for _, key := range []string{"saved_path", "file_path", "output", "path"} {
				if p, ok := env.Data[key].(string); ok && strings.TrimSpace(p) != "" {
					if info, stErr := os.Stat(p); stErr == nil && !info.IsDir() {
						return normalizeDownloadedImagePath(p)
					}
				}
			}
		}
	}

	// Fallback: check exact path or auto-extended sibling (<targetPath>.*).
	if info, stErr := os.Stat(targetPath); stErr == nil && !info.IsDir() {
		return normalizeDownloadedImagePath(targetPath)
	}
	if matches, gErr := filepath.Glob(targetPath + ".*"); gErr == nil && len(matches) > 0 {
		return normalizeDownloadedImagePath(matches[0])
	}
	return "", errors.New("media download did not produce a local file")
}

// normalizeDownloadedImagePath ensures downloaded files carry a web-safe image extension
// so handleGetDocAsset serves the proper Content-Type.
func normalizeDownloadedImagePath(p string) (string, error) {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return p, nil
	}
	// Detect magic bytes if lark-cli saved without an extension.
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	head := make([]byte, 16)
	n, _ := f.Read(head)
	_ = f.Close()
	head = head[:n]

	detected := ".png"
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		detected = ".jpg"
	} else if len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a") {
		detected = ".gif"
	} else if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		detected = ".webp"
	} else if strings.Contains(strings.ToLower(string(head)), "<svg") {
		detected = ".svg"
	}

	newPath := p + detected
	if err := os.Rename(p, newPath); err != nil {
		return p, nil
	}
	return newPath, nil
}

func formatFeishuTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if sec, err := strconv.ParseInt(raw, 10, 64); err == nil && sec > 0 {
		if sec > 1e12 {
			sec /= 1000
		}
		return time.Unix(sec, 0).UTC().Format(time.RFC3339)
	}
	return raw
}
