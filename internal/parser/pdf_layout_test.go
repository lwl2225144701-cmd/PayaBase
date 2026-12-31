package parser

import (
	"strings"
	"testing"
)

func TestPDFTOCLeaderLinesStaySeparateWithoutBreakingBodyNumbers(t *testing.T) {
	// 1. Direct helper checks for dot, ellipsis, and middot TOC leaders.
	for _, s := range []string{
		"1.4 非功能目标 ...... 5",
		"2 总体技术架构 ...... 6",
		"附录 A …… 15",
		"3.2 安全边界 ····· 12",
	} {
		if !isPDFTOCLine(s) {
			t.Errorf("expected isPDFTOCLine(%q) = true", s)
		}
	}
	for _, s := range []string{
		"2 个月后系统正式切换至新集群运行。",
		"版本说明：共包含 6 个核心模块",
		strings.Repeat("很长的正文内容", 20) + " ...... 6",
	} {
		if isPDFTOCLine(s) {
			t.Errorf("expected isPDFTOCLine(%q) = false", s)
		}
	}

	// 2. TOC block layout: large-font "目录" heading + consecutive TOC leader entries
	//    including dotless top-level entry ("2 总体技术架构 ...... 6") and "附录 A ...... 15"
	//    at uniform tight vertical spacing (paraBreak=false).
	//    Every TOC entry must stay its own paragraph and the heading must never swallow the first entry.
	tocLines := []pdfLine{
		{y: 720, fontSize: 16.0, text: "目录", cells: []pdfCell{{text: "目录", xStart: 72, xEnd: 110}}},
		{y: 696, fontSize: 10.0, text: "1.4 非功能目标 ...... 5", cells: []pdfCell{{text: "1.4 非功能目标 ...... 5", xStart: 72, xEnd: 520}}},
		{y: 680, fontSize: 10.0, text: "2 总体技术架构 ...... 6", cells: []pdfCell{{text: "2 总体技术架构 ...... 6", xStart: 72, xEnd: 520}}},
		{y: 664, fontSize: 10.0, text: "2.1 分层设计 …… 7", cells: []pdfCell{{text: "2.1 分层设计 …… 7", xStart: 72, xEnd: 520}}},
		{y: 648, fontSize: 10.0, text: "附录 A ...... 15", cells: []pdfCell{{text: "附录 A ...... 15", xStart: 72, xEnd: 520}}},
	}
	// Also cover same-size heading right above TOC entry to verify tryConsumePDFHeading breaks on isPDFTOCLine.
	sameSizeHeadingTOC := []pdfLine{
		{y: 720, fontSize: 14.0, text: "文档目录", cells: []pdfCell{{text: "文档目录", xStart: 72, xEnd: 140}}},
		{y: 700, fontSize: 14.0, text: "1 概述 ...... 1", cells: []pdfCell{{text: "1 概述 ...... 1", xStart: 72, xEnd: 520}}},
	}

	annotateParagraphBreaks(tocLines, 10.0)
	gotTOC := assemblePDFBlocks(tocLines, 10.0)
	wantBlocks := []string{
		"### 目录",
		"1.4 非功能目标 ...... 5",
		"2 总体技术架构 ...... 6",
		"2.1 分层设计 …… 7",
		"附录 A ...... 15",
	}
	gotBlocks := strings.Split(gotTOC, "\n\n")
	if len(gotBlocks) != len(wantBlocks) {
		t.Fatalf("expected %d separate TOC blocks, got %d:\n%s", len(wantBlocks), len(gotBlocks), gotTOC)
	}
	for i, want := range wantBlocks {
		if strings.TrimSpace(gotBlocks[i]) != want {
			t.Errorf("block[%d] = %q, want %q", i, gotBlocks[i], want)
		}
	}

	headMD, consumed := tryConsumePDFHeading(sameSizeHeadingTOC, 0, 10.0)
	if consumed != 1 || headMD != "### 文档目录" {
		t.Errorf("expected tryConsumePDFHeading to stop before TOC line, got consumed=%d md=%q", consumed, headMD)
	}

	// 3. Normal body prose wrapping onto a line starting with "2 个月后..." must NOT split paragraphs.
	bodyLines := []pdfLine{
		{y: 500, fontSize: 10.0, text: "项目完成一期上线验证后进入稳定观察阶段，并在后续", cells: []pdfCell{{text: "项目完成一期上线验证后进入稳定观察阶段，并在后续", xStart: 72, xEnd: 500}}},
		{y: 484, fontSize: 10.0, text: "2 个月后全面推广到全部业务部门使用。", cells: []pdfCell{{text: "2 个月后全面推广到全部业务部门使用。", xStart: 72, xEnd: 360}}},
	}
	annotateParagraphBreaks(bodyLines, 10.0)
	gotBody := assemblePDFBlocks(bodyLines, 10.0)
	wantBody := "项目完成一期上线验证后进入稳定观察阶段，并在后续 2 个月后全面推广到全部业务部门使用。"
	if gotBody != wantBody {
		t.Fatalf("expected normal body wrap starting with '2 个月后...' to remain a single paragraph:\nwant: %q\ngot:  %q", wantBody, gotBody)
	}
}
