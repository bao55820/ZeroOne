package utils

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// slugKeywordMap 常见中文技术词 -> 英文，用于在中文标题中提取语义化关键词。
// 仅收录高频、含义明确的词，避免把标题里所有中文都强行翻译导致 slug 过长或语义混乱。
var slugKeywordMap = map[string]string{
	"详解": "detail",
	"实战": "practice",
	"实践": "practice",
	"原理": "principle",
	"指南": "guide",
	"教程": "tutorial",
	"进阶": "advanced",
	"基础": "basics",
	"配置": "config",
	"部署": "deploy",
	"优化": "optimize",
	"安装": "install",
	"简介": "intro",
	"概述": "overview",
	"案例": "case",
	"总结": "summary",
}

var (
	// 匹配字母、数字与点（点用于保留 "1.1"、"4.1" 这类章节号）
	asciiTokenRe = regexp.MustCompile(`[A-Za-z0-9.]+`)
	// 仅允许小写字母、数字、连字符，其余统一替换为连字符
	nonSlugRe = regexp.MustCompile(`[^a-z0-9-]+`)
	// 连续多个连字符合并为一个
	multiDashRe = regexp.MustCompile(`-{2,}`)
	// 至少包含一个字母，用于排除「纯数字 slug」（纯数字会与旧的 /post/{id} 路由混淆）
	letterRe = regexp.MustCompile(`[a-z]`)
)

// GenerateSlug 根据文章标题生成语义化 slug。
//
// 处理规则：
//  1. 将标题中已知的中文关键词（如「详解」）替换为对应英文，保留出现顺序；
//  2. 按出现顺序提取字母 / 数字 / 章节号（如「1.1」「4.1」）片段；
//  3. 统一转小写，点号转连字符，只保留字母数字与连字符，去掉多余连字符；
//  4. 若最终无法提取出任何有效字符，回退为 "article-{id}" 格式。
//
// 示例：
//
//	"Golang入门：1.1从诞生哲学到 Hello World" -> "golang-1-1-hello-world"
//	"4.1 Pod 详解：最小调度单元"              -> "4-1-pod-detail"
func GenerateSlug(title string, id uint) string {
	s := title

	// 1. 中文关键词映射为英文（按长度降序替换，避免短词先匹配造成截断）
	keys := make([]string, 0, len(slugKeywordMap))
	for k := range slugKeywordMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, zh := range keys {
		s = strings.ReplaceAll(s, zh, " "+slugKeywordMap[zh]+" ")
	}

	// 2. 按出现顺序提取 ASCII（字母 / 数字 / 点）片段
	tokens := asciiTokenRe.FindAllString(s, -1)
	joined := strings.Join(tokens, "-")

	// 3. 规整：小写、点转连字符、去除非法字符、合并连字符
	joined = normalizeSlug(joined)

	// 4. fallback：为空，或不含任何字母（纯数字 slug 会与旧的 /post/{id} 路由冲突）时，回退为 article-{id}
	if joined == "" || !letterRe.MatchString(joined) {
		return fmt.Sprintf("article-%d", id)
	}
	return joined
}

// SanitizeSlug 规整用户在后台手动输入的 slug，使其符合 URL 规范。
// 为空时返回空字符串，由调用方决定是否回退到自动生成。
func SanitizeSlug(raw string) string {
	return normalizeSlug(raw)
}

// normalizeSlug 统一 slug 规整逻辑：小写、点转连字符、仅保留 [a-z0-9-]、合并并去除首尾连字符。
func normalizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, ".", "-")
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}
