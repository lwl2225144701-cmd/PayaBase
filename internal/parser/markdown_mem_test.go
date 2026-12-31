package parser

import (
	"errors"
	"strings"
	"testing"
)

func TestBuildParsedMarkdownDocumentMatchesLocalUpload(t *testing.T) {
	raw := "\uFEFF# 飞书连接器架构\r\n\r\n核心设计说明。\r\n\r\n## 1. 按需导入\r\n\r\n支持知识空间勾选导入。\r\n\r\n## 2. 增量同步\r\n\r\n比对 revision_id 决定是否更新。\r\n"

	memDoc, err := BuildParsedMarkdownDocument("飞书连接器架构", raw)
	if err != nil {
		t.Fatalf("BuildParsedMarkdownDocument failed: %v", err)
	}
	fileDoc, err := Parse("feishu.md", []byte(raw))
	if err != nil {
		t.Fatalf("Parse(.md) failed: %v", err)
	}

	if memDoc.FileType != "md" {
		t.Fatalf("expected file_type=md, got %q", memDoc.FileType)
	}
	if memDoc.ContentMD != fileDoc.ContentMD {
		t.Fatalf("ContentMD mismatch:\nmem:  %q\nfile: %q", memDoc.ContentMD, fileDoc.ContentMD)
	}
	if len(memDoc.Sections) != len(fileDoc.Sections) || len(memDoc.Sections) < 3 {
		t.Fatalf("section count mismatch: mem=%d file=%d", len(memDoc.Sections), len(fileDoc.Sections))
	}
	for i := range memDoc.Sections {
		ms, fs := memDoc.Sections[i], fileDoc.Sections[i]
		if ms.Heading != fs.Heading || ms.StartLine != fs.StartLine || ms.EndLine != fs.EndLine || ms.Level != fs.Level {
			t.Fatalf("section %d mismatch:\nmem:  %+v\nfile: %+v", i, ms, fs)
		}
	}
	if len(memDoc.Outline) != len(memDoc.Sections) {
		t.Fatalf("outline length mismatch: outline=%d sections=%d", len(memDoc.Outline), len(memDoc.Sections))
	}
}

func TestBuildParsedMarkdownDocumentHeadinglessMatchesLocalUpload(t *testing.T) {
	raw := "第一段正文内容。\n\n第二段正文内容。"
	memDoc, err := BuildParsedMarkdownDocument("备忘录", raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	fileDoc, err := Parse("memo.md", []byte(raw))
	if err != nil {
		t.Fatalf("Parse(.md) failed: %v", err)
	}
	if len(memDoc.Sections) != 1 || len(fileDoc.Sections) != 1 {
		t.Fatalf("expected 1 section, got mem=%d file=%d", len(memDoc.Sections), len(fileDoc.Sections))
	}
	if memDoc.Sections[0].Heading != fileDoc.Sections[0].Heading || memDoc.Sections[0].StartLine != fileDoc.Sections[0].StartLine {
		t.Fatalf("headingless section mismatch: mem=%+v file=%+v", memDoc.Sections[0], fileDoc.Sections[0])
	}
	if !strings.Contains(memDoc.ContentMD, "第一段正文内容") {
		t.Fatalf("missing body text: %q", memDoc.ContentMD)
	}
}

func TestBuildParsedMarkdownDocumentRejectsEmpty(t *testing.T) {
	_, err := BuildParsedMarkdownDocument("空文档", "   \n\t\r\n  ")
	if !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("expected ErrEmptyContent, got %v", err)
	}
}
