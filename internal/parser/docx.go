package parser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

const maxDocxAssetBytes = 10 << 20 // 10 MB safety cap per embedded image

type docxAssetCollector struct {
	zipFiles      map[string]*zip.File
	rels          map[string]string // rId -> zip path (e.g. "word/media/image1.png")
	styleHeadings map[string]int    // styleId -> heading level 1..6 (from word/styles.xml)
	urlPrefix     string
	extracted     map[string]string // zip path -> safe filename
	assets        []ExtractedAsset
}

func newDocxAssetCollector(zr *zip.Reader, urlPrefix string) *docxAssetCollector {
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	c := &docxAssetCollector{
		zipFiles:      files,
		rels:          parseDocxRels(files["word/_rels/document.xml.rels"]),
		styleHeadings: parseDocxStyles(files["word/styles.xml"]),
		urlPrefix:     strings.TrimRight(strings.TrimSpace(urlPrefix), "/"),
		extracted:     make(map[string]string),
	}
	return c
}

// parseDocxStyles parses word/styles.xml to resolve paragraph styleId -> heading level (1..6),
// including Chinese Word / WPS opaque IDs (e.g. "a3", "2") via <w:name>, <w:outlineLvl>, and <w:basedOn>.
func parseDocxStyles(f *zip.File) map[string]int {
	out := make(map[string]int)
	if f == nil {
		return out
	}
	rc, err := f.Open()
	if err != nil {
		return out
	}
	defer rc.Close()

	type rawStyle struct {
		name       string
		basedOn    string
		outlineLvl int // 1..6, 0 if unset
	}
	styles := make(map[string]*rawStyle)

	dec := xml.NewDecoder(rc)
	var curID string
	var cur *rawStyle
	styleDepth := 0

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if styleDepth == 0 {
				if el.Name.Local == "style" {
					var stType, stID string
					for _, attr := range el.Attr {
						switch attr.Name.Local {
						case "type":
							stType = attr.Value
						case "styleId":
							stID = attr.Value
						}
					}
					if stID != "" && (stType == "" || stType == "paragraph") {
						curID = stID
						cur = &rawStyle{}
						styles[stID] = cur
					}
					styleDepth = 1
				}
				continue
			}
			styleDepth++
			if cur != nil {
				switch el.Name.Local {
				case "name":
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							cur.name = attr.Value
						}
					}
				case "basedOn":
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							cur.basedOn = attr.Value
						}
					}
				case "outlineLvl":
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							if n, convErr := strconv.Atoi(attr.Value); convErr == nil && n >= 0 && n <= 5 {
								cur.outlineLvl = n + 1
							}
						}
					}
				}
			}
		case xml.EndElement:
			if styleDepth > 0 {
				styleDepth--
				if styleDepth == 0 {
					curID = ""
					cur = nil
				}
			}
		}
	}
	_ = curID

	var resolve func(id string, hops int) int
	resolve = func(id string, hops int) int {
		if id == "" || hops > 8 {
			return 0
		}
		if lvl, ok := out[id]; ok {
			return lvl
		}
		if lvl := detectHeadingLevel(id); lvl > 0 {
			out[id] = lvl
			return lvl
		}
		st, ok := styles[id]
		if !ok {
			return 0
		}
		if st.outlineLvl >= 1 && st.outlineLvl <= 6 {
			out[id] = st.outlineLvl
			return st.outlineLvl
		}
		if lvl := detectHeadingLevel(st.name); lvl > 0 {
			out[id] = lvl
			return lvl
		}
		if st.basedOn != "" && st.basedOn != id {
			if lvl := resolve(st.basedOn, hops+1); lvl > 0 {
				out[id] = lvl
				return lvl
			}
		}
		return 0
	}

	for id := range styles {
		resolve(id, 0)
	}
	return out
}

func (c *docxAssetCollector) resolveHeadingLevel(styleVal string) int {
	if c != nil && len(c.styleHeadings) > 0 {
		if lvl, ok := c.styleHeadings[styleVal]; ok && lvl >= 1 && lvl <= 6 {
			return lvl
		}
	}
	return detectHeadingLevel(styleVal)
}

func parseDocxRels(f *zip.File) map[string]string {
	out := make(map[string]string)
	if f == nil {
		return out
	}
	rc, err := f.Open()
	if err != nil {
		return out
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		el, ok := tok.(xml.StartElement)
		if !ok || el.Name.Local != "Relationship" {
			continue
		}
		var id, target, targetMode string
		for _, attr := range el.Attr {
			switch attr.Name.Local {
			case "Id":
				id = attr.Value
			case "Target":
				target = attr.Value
			case "TargetMode":
				targetMode = attr.Value
			}
		}
		if id == "" || target == "" || strings.EqualFold(targetMode, "External") {
			continue
		}
		clean := path.Clean("word/" + strings.TrimPrefix(target, "/"))
		if strings.HasPrefix(clean, "word/") {
			out[id] = clean
		}
	}
	return out
}

func (c *docxAssetCollector) resolveImage(rID, alt string) string {
	zipPath, ok := c.rels[rID]
	if !ok {
		return ""
	}
	ext := strings.ToLower(path.Ext(zipPath))
	mime, supported := webImageMIME(ext)
	if !supported {
		return ""
	}

	safeName, exists := c.extracted[zipPath]
	if !exists {
		zf, ok := c.zipFiles[zipPath]
		if !ok {
			return ""
		}
		rc, err := zf.Open()
		if err != nil {
			return ""
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxDocxAssetBytes+1))
		_ = rc.Close()
		if err != nil || len(data) == 0 || len(data) > maxDocxAssetBytes {
			return ""
		}
		safeName = fmt.Sprintf("img_%02d%s", len(c.assets)+1, ext)
		c.extracted[zipPath] = safeName
		c.assets = append(c.assets, ExtractedAsset{
			Filename: safeName,
			MIMEType: mime,
			Data:     data,
		})
	}

	cleanAlt := strings.Join(strings.Fields(strings.NewReplacer("[", " ", "]", " ").Replace(alt)), " ")
	if cleanAlt == "" {
		cleanAlt = fmt.Sprintf("文档插图 %s", strings.TrimSuffix(safeName, ext))
	}

	url := safeName
	if c.urlPrefix != "" {
		url = c.urlPrefix + "/" + safeName
	} else {
		url = "assets/" + safeName
	}
	return fmt.Sprintf("![%s](%s)", cleanAlt, url)
}

func webImageMIME(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".svg":
		return "image/svg+xml", true
	default:
		return "", false
	}
}

// extractDocxMarkdown parses a .docx archive using pure Go stdlib, preserving
// Heading1..6 styles as Markdown headings, Word tables as GFM Markdown tables,
// and embedded DrawingML/VML images as externalized local assets referenced via Markdown.
func extractDocxMarkdown(data []byte, assetURLPrefix string) (string, []ExtractedAsset, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, fmt.Errorf("DOCX 文件解析失败（无效 zip 容器）: %w", err)
	}

	collector := newDocxAssetCollector(zr, assetURLPrefix)
	docFile := collector.zipFiles["word/document.xml"]
	if docFile == nil {
		return "", nil, fmt.Errorf("DOCX 缺少 word/document.xml")
	}

	rc, err := docFile.Open()
	if err != nil {
		return "", nil, fmt.Errorf("读取 word/document.xml 失败: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var blocks []string

	// Walk to <w:body>, then recursively parse paragraphs, tables, and <w:sdt> content controls.
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, fmt.Errorf("解析 DOCX XML 失败: %w", err)
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "body" {
			if err := parseDocxContainer(dec, collector, &blocks); err != nil {
				return "", nil, fmt.Errorf("解析 DOCX XML 失败: %w", err)
			}
			break
		}
	}

	return normalizeText(strings.Join(blocks, "\n\n")), collector.assets, nil
}

// parseDocxContainer recursively extracts top-level paragraphs and tables from <w:body>
// as well as nested containers such as <w:sdt>/<w:sdtContent> (Word content controls),
// <w:ins> (tracked insertions), and <w:smartTag>.
func parseDocxContainer(dec *xml.Decoder, collector *docxAssetCollector, blocks *[]string) error {
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "p":
				md, err := parseDocxParagraph(dec, collector)
				if err != nil {
					return err
				}
				if md != "" {
					*blocks = append(*blocks, md)
				}
			case "tbl":
				md, err := parseDocxTable(dec, collector)
				if err != nil {
					return err
				}
				if md != "" {
					*blocks = append(*blocks, md)
				}
			case "sdt", "sdtContent", "ins", "smartTag", "customXml", "txbxContent":
				if err := parseDocxContainer(dec, collector, blocks); err != nil {
					return err
				}
			default:
				if err := dec.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			return nil
		}
	}
}

func parseDocxParagraph(dec *xml.Decoder, collector *docxAssetCollector) (string, error) {
	var textBuf strings.Builder
	var images []string
	var textboxBlocks []string
	seenRelInPara := make(map[string]struct{})
	pendingAlt := ""
	headingLevel := 0
	depth := 1
	inOuterPPr := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			// Skip AlternateContent Fallback branches, Word tracked-change deletions,
			// moved-from text, and raw field instruction codes.
			switch el.Name.Local {
			case "Fallback", "del", "moveFrom", "instrText", "fldChar":
				if err := dec.Skip(); err != nil {
					return "", err
				}
				continue
			case "txbxContent":
				// Parse nested textbox content in isolation so inner <w:pStyle> never overwrites
				// the outer paragraph's headingLevel.
				if err := parseDocxContainer(dec, collector, &textboxBlocks); err != nil {
					return "", err
				}
				continue
			}

			depth++
			if el.Name.Local == "pPr" && depth == 2 {
				inOuterPPr = true
			}

			switch el.Name.Local {
			case "pStyle":
				if inOuterPPr {
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							if lvl := collector.resolveHeadingLevel(attr.Value); lvl > 0 {
								headingLevel = lvl
							}
						}
					}
				}
			case "outlineLvl":
				if inOuterPPr {
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							if n, err := strconv.Atoi(attr.Value); err == nil && n >= 0 && n <= 5 && headingLevel == 0 {
								headingLevel = n + 1
							}
						}
					}
				}
			case "docPr", "cNvPr":
				var descr, name string
				for _, attr := range el.Attr {
					switch attr.Name.Local {
					case "descr":
						descr = strings.TrimSpace(attr.Value)
					case "name":
						name = strings.TrimSpace(attr.Value)
					}
				}
				if descr != "" {
					pendingAlt = descr
				} else if name != "" && pendingAlt == "" {
					pendingAlt = name
				}
			case "blip":
				if collector != nil {
					for _, attr := range el.Attr {
						if attr.Name.Local == "embed" && attr.Value != "" {
							if _, dup := seenRelInPara[attr.Value]; !dup {
								seenRelInPara[attr.Value] = struct{}{}
								if mdImg := collector.resolveImage(attr.Value, pendingAlt); mdImg != "" {
									images = append(images, mdImg)
								}
							}
							pendingAlt = ""
						}
					}
				}
			case "imagedata":
				if collector != nil {
					var rID, title string
					for _, attr := range el.Attr {
						switch attr.Name.Local {
						case "id":
							rID = attr.Value
						case "title":
							title = strings.TrimSpace(attr.Value)
						}
					}
					if rID != "" {
						if _, dup := seenRelInPara[rID]; !dup {
							seenRelInPara[rID] = struct{}{}
							alt := title
							if alt == "" {
								alt = pendingAlt
							}
							if mdImg := collector.resolveImage(rID, alt); mdImg != "" {
								images = append(images, mdImg)
							}
						}
						pendingAlt = ""
					}
				}
			case "t":
				var chunk string
				if err := dec.DecodeElement(&chunk, &el); err != nil {
					return "", err
				}
				depth--
				textBuf.WriteString(chunk)
			case "tab":
				textBuf.WriteString(" ")
			case "br", "cr":
				textBuf.WriteString("\n")
			}
		case xml.EndElement:
			if inOuterPPr && depth == 2 && el.Name.Local == "pPr" {
				inOuterPPr = false
			}
			depth--
		}
	}

	text := strings.TrimSpace(strings.ReplaceAll(textBuf.String(), "\u00A0", " "))
	if text == "" && len(images) == 0 && len(textboxBlocks) == 0 {
		return "", nil
	}

	var parts []string
	if text != "" {
		if headingLevel >= 1 && headingLevel <= 6 {
			title := strings.Join(strings.Fields(text), " ")
			parts = append(parts, strings.Repeat("#", headingLevel)+" "+title)
		} else {
			parts = append(parts, text)
		}
	}
	if len(images) > 0 {
		parts = append(parts, strings.Join(images, "\n\n"))
	}
	if len(textboxBlocks) > 0 {
		parts = append(parts, strings.Join(textboxBlocks, "\n\n"))
	}
	return strings.Join(parts, "\n\n"), nil
}

func parseDocxTable(dec *xml.Decoder, collector *docxAssetCollector) (string, error) {
	var rows [][]string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if el.Name.Local == "tr" {
				row, err := parseDocxTableRow(dec, collector)
				if err != nil {
					return "", err
				}
				depth--
				if len(row) > 0 {
					rows = append(rows, row)
				}
			}
		case xml.EndElement:
			depth--
		}
	}

	if len(rows) == 0 {
		return "", nil
	}

	colCount := 0
	for _, r := range rows {
		if len(r) > colCount {
			colCount = len(r)
		}
	}
	if colCount == 0 {
		return "", nil
	}

	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteString("|")
		for i := 0; i < colCount; i++ {
			cell := ""
			if i < len(cells) {
				cell = sanitizeTableCell(cells[i])
			}
			b.WriteString(" ")
			b.WriteString(cell)
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}

	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < colCount; i++ {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func parseDocxTableRow(dec *xml.Decoder, collector *docxAssetCollector) ([]string, error) {
	var cells []string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if el.Name.Local == "tc" {
				cell, err := parseDocxTableCell(dec, collector)
				if err != nil {
					return nil, err
				}
				depth--
				cells = append(cells, cell)
			}
		case xml.EndElement:
			depth--
		}
	}
	return cells, nil
}

func parseDocxTableCell(dec *xml.Decoder, collector *docxAssetCollector) (string, error) {
	var paras []string
	depth := 1

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if el.Name.Local == "sdtPr" || el.Name.Local == "tcPr" || el.Name.Local == "del" {
				if err := dec.Skip(); err != nil {
					return "", err
				}
				continue
			}
			depth++
			if el.Name.Local == "p" {
				p, err := parseDocxParagraph(dec, collector)
				if err != nil {
					return "", err
				}
				depth--
				// Strip heading hashes inside table cells.
				p = strings.TrimLeft(p, "# ")
				if p != "" {
					paras = append(paras, p)
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	return strings.Join(paras, " "), nil
}

func sanitizeTableCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func detectHeadingLevel(styleVal string) int {
	s := strings.ToLower(strings.TrimSpace(styleVal))
	// Common English & Chinese Word heading style IDs:
	// "Heading1".."Heading6", "heading 1", "1".."6", "标题 1".."标题 6"
	for _, prefix := range []string{"heading", "标题"} {
		if strings.HasPrefix(s, prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			if n, err := strconv.Atoi(rest); err == nil && n >= 1 && n <= 6 {
				return n
			}
		}
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '6' {
		return int(s[0] - '0')
	}
	return 0
}
