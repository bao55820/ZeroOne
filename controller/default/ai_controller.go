package _default

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

// AIController 前台「百宝箱」AI 在线问答
type AIController struct{}

func NewAIController() *AIController {
	return &AIController{}
}

// Page 渲染百宝箱 AI 问答页面
func (a *AIController) Page(ctx *gin.Context) {
	setting, _ := model.GetSetting()
	data := buildDefaultTemplateData(setting)
	data["categories"] = getNavTree()
	data["active"] = "baobao"
	ctx.HTML(http.StatusOK, "default/baobao.html", data)
}

// aiChatRequest 前端请求体
type aiChatRequest struct {
	Query          string `json:"query"`
	ConversationID string `json:"conversationId"`
	UserID         string `json:"userId"`
}

// getOrCreateAIUserID 从 Cookie 读取或生成稳定的匿名用户 ID，确保转发给上游的 userId 不为空。
func getOrCreateAIUserID(ctx *gin.Context) string {
	if uid, err := ctx.Cookie("baobao_uid"); err == nil {
		uid = strings.TrimSpace(uid)
		if uid != "" {
			return uid
		}
	}

	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		uid := fmt.Sprintf("web-%d", time.Now().UnixNano())
		ctx.SetCookie("baobao_uid", uid, 180*24*3600, "/", "", false, true)
		return uid
	}

	uid := "web-" + hex.EncodeToString(buf)
	ctx.SetCookie("baobao_uid", uid, 180*24*3600, "/", "", false, true)
	return uid
}

// tboxRequestBody 转发给对话型智能体的请求体
type tboxRequestBody struct {
	AppID          string `json:"appId"`
	Query          string `json:"query"`
	UserID         string `json:"userId"`
	ConversationID string `json:"conversationId,omitempty"`
	Stream         bool   `json:"stream"`
}

// tboxStreamEvent 上游 SSE 单条事件结构。
// 注意：api.tbox.cn 返回的 payload 是 JSON 序列化后的字符串，需要二次反序列化。
type tboxStreamEvent struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

type tboxStreamPayload struct {
	Text           string `json:"text"`
	ConversationID string `json:"conversationId"`
}

// Chat 以 SSE 方式代理转发对话型智能体接口
func (a *AIController) Chat(ctx *gin.Context) {
	var req aiChatRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "请求参数错误"})
		return
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "问题不能为空"})
		return
	}
	if strings.TrimSpace(req.UserID) == "" {
		req.UserID = getOrCreateAIUserID(ctx)
	} else {
		req.UserID = strings.TrimSpace(req.UserID)
	}

	// 取启用中的 tbox_chat 配置（第一条）
	var cfg model.SdkConfig
	if err := db.DB.Where("is_active = ? AND sdk_type = ?", 1, "tbox_chat").Order("id asc").First(&cfg).Error; err != nil {
		ctx.JSON(http.StatusServiceUnavailable, gin.H{"code": 503, "msg": "AI 服务尚未配置，请先在后台「百宝箱SDK管理」中添加并启用配置"})
		return
	}
	apiURL := strings.TrimSpace(cfg.ApiURL)
	if apiURL == "" {
		apiURL = "https://api.tbox.cn/api/chat"
	}

	upstreamBody := tboxRequestBody{
		AppID:          cfg.AppID,
		Query:          req.Query,
		UserID:         req.UserID,
		ConversationID: strings.TrimSpace(req.ConversationID),
		Stream:         true,
	}
	bodyBytes, _ := json.Marshal(upstreamBody)

	upstreamReq, err := http.NewRequestWithContext(ctx.Request.Context(), http.MethodPost, apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "创建上游请求失败"})
		return
	}
	upstreamReq.Header.Set("Authorization", strings.TrimSpace(cfg.ApiKey))
	upstreamReq.Header.Set("Content-Type", "application/json")
	upstreamReq.Header.Set("Accept", "text/event-stream")

	client := &http.Client{}
	resp, err := client.Do(upstreamReq)
	if err != nil {
		ctx.JSON(http.StatusBadGateway, gin.H{"code": 502, "msg": "调用 AI 服务失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	// SSE 响应头
	ctx.Writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	ctx.Writer.Header().Set("Cache-Control", "no-cache")
	ctx.Writer.Header().Set("Connection", "keep-alive")
	ctx.Writer.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := ctx.Writer.(http.Flusher)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "服务器不支持流式响应"})
		return
	}

	if resp.StatusCode != http.StatusOK {
		errBytes, _ := io.ReadAll(resp.Body)
		writeSSE(ctx.Writer, map[string]interface{}{
			"type":    "error",
			"message": fmt.Sprintf("AI 服务返回错误(%d): %s", resp.StatusCode, strings.TrimSpace(string(errBytes))),
		})
		flusher.Flush()
		return
	}

	reader := bufio.NewReader(resp.Body)
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if payload != "" && payload != "[DONE]" {
					var evt tboxStreamEvent
					if jsonErr := json.Unmarshal([]byte(payload), &evt); jsonErr == nil && evt.Type == "chunk" {
						var chunk tboxStreamPayload
						if payloadErr := json.Unmarshal([]byte(evt.Payload), &chunk); payloadErr != nil {
							continue
						}

						out := map[string]interface{}{"type": "chunk"}
						if chunk.Text != "" {
							out["text"] = chunk.Text
						}
						if chunk.ConversationID != "" {
							out["conversationId"] = chunk.ConversationID
						}
						writeSSE(ctx.Writer, out)
						flusher.Flush()
					}
				}
			}
		}
		if readErr != nil {
			break
		}
	}

	writeSSE(ctx.Writer, map[string]interface{}{"type": "done"})
	flusher.Flush()
}

// writeSSE 以 SSE data 行格式写出 JSON
func writeSSE(w io.Writer, data interface{}) {
	b, _ := json.Marshal(data)
	fmt.Fprintf(w, "data: %s\n\n", b)
}

// tboxConversationCreateBody 创建会话请求体
type tboxConversationCreateBody struct {
	AppID  string `json:"appId"`
	UserID string `json:"userId"`
}

// tboxConversationCreateResp 创建会话响应
type tboxConversationCreateResp struct {
	Data      string `json:"data"`
	ErrorCode string `json:"errorCode"`
	ErrorMsg  string `json:"errorMsg"`
	Success   bool   `json:"success"`
}

// deriveTboxBaseURL 从 chat 接口地址推导 API 根地址（如 https://api.tbox.cn/api/chat -> https://api.tbox.cn）
func deriveTboxBaseURL(apiURL string) string {
	apiURL = strings.TrimSpace(apiURL)
	if apiURL == "" {
		return "https://api.tbox.cn"
	}
	if idx := strings.Index(apiURL, "/api/"); idx >= 0 {
		return apiURL[:idx]
	}
	return strings.TrimRight(apiURL, "/")
}

// CreateConversation 页面加载时创建会话以触发开场白。
// 若 SDK 未配置或上游失败，静默降级，返回空 conversationId，不影响正常聊天。
func (a *AIController) CreateConversation(ctx *gin.Context) {
	userID := getOrCreateAIUserID(ctx)

	var cfg model.SdkConfig
	if err := db.DB.Where("is_active = ? AND sdk_type = ?", 1, "tbox_chat").Order("id asc").First(&cfg).Error; err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 200, "conversationId": "", "userId": userID})
		return
	}

	createURL := deriveTboxBaseURL(cfg.ApiURL) + "/api/conversation/create"
	reqBody, _ := json.Marshal(tboxConversationCreateBody{AppID: cfg.AppID, UserID: userID})

	upReq, err := http.NewRequestWithContext(ctx.Request.Context(), http.MethodPost, createURL, bytes.NewReader(reqBody))
	if err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 200, "conversationId": "", "userId": userID})
		return
	}
	upReq.Header.Set("Authorization", strings.TrimSpace(cfg.ApiKey))
	upReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(upReq)
	if err != nil {
		ctx.JSON(http.StatusOK, gin.H{"code": 200, "conversationId": "", "userId": userID})
		return
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	var parsed tboxConversationCreateResp
	if err := json.Unmarshal(respBytes, &parsed); err != nil || !parsed.Success {
		ctx.JSON(http.StatusOK, gin.H{"code": 200, "conversationId": "", "userId": userID})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"code": 200, "conversationId": parsed.Data, "userId": userID})
}
