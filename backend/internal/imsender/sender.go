// Package imsender 实现企微 / 钉钉 / QQ 三平台 IM 主动投递器，复用 internal/im
// 的签名算法。Send 语义与 alert.Sender 对齐（投递一条消息，非 2xx 返回 error），
// 但本包不依赖 alert，仅定义自己的最小 Message 与 Sender，供 Wave4 在 main 层
// 适配为 alert.Sender（Send(ctx, alert.Dispatch) error）。
package imsender

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aiops/internal/im"
)

// Message 是投递的最小消息结构。
type Message struct {
	Title   string
	Content string
}

// Sender 投递一条消息到指定 IM 目标（webhook）。
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// ---- 企业微信 ----

// WecomSender 投递到企业微信群机器人。webhook URL 已含 key，无需加签，直接 POST。
type WecomSender struct {
	webhookURL string
	client     *http.Client
}

// NewWecomSender 构造企业微信投递器。
func NewWecomSender(webhookURL string) *WecomSender {
	return &WecomSender{webhookURL: webhookURL, client: http.DefaultClient}
}

type wecomMarkdownReq struct {
	MsgType  string        `json:"msgtype"`
	Markdown wecomMarkdown `json:"markdown"`
}

type wecomMarkdown struct {
	Content string `json:"content"`
}

func (s *WecomSender) Send(ctx context.Context, msg Message) error {
	payload := wecomMarkdownReq{
		MsgType:  "markdown",
		Markdown: wecomMarkdown{Content: msg.Content},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return doPost(ctx, s.client, s.webhookURL, body, nil)
}

// ---- 钉钉 ----

// DingtalkSender 投递到钉钉自定义机器人。webhook URL 追加 timestamp 与 sign，
// sign = im.Sign(毫秒时间戳, secret)。
type DingtalkSender struct {
	webhookURL string
	secret     string
	client     *http.Client
}

// NewDingtalkSender 构造钉钉投递器。
func NewDingtalkSender(webhookURL, secret string) *DingtalkSender {
	return &DingtalkSender{webhookURL: webhookURL, secret: secret, client: http.DefaultClient}
}

type dingtalkMarkdownReq struct {
	MsgType  string           `json:"msgtype"`
	Markdown dingtalkMarkdown `json:"markdown"`
}

type dingtalkMarkdown struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

func (s *DingtalkSender) Send(ctx context.Context, msg Message) error {
	timestamp := time.Now().UnixMilli()
	sign := im.Sign(timestamp, s.secret)
	url := appendQuery(s.webhookURL,
		"timestamp", strconv.FormatInt(timestamp, 10),
		"sign", sign,
	)
	payload := dingtalkMarkdownReq{
		MsgType:  "markdown",
		Markdown: dingtalkMarkdown{Title: msg.Title, Text: msg.Content},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return doPost(ctx, s.client, url, body, nil)
}

// ---- QQ ----

// QQSender 投递到 QQ 官方 webhook。MVP：POST JSON 消息并附带 Ed25519 签名头，
// 签名为 ed25519.Sign(seed 派生私钥, timestamp+body)，timestamp 为秒级字符串。
type QQSender struct {
	webhookURL string
	seed       string // base64 编码的 32 字节 Ed25519 seed
	client     *http.Client
}

// NewQQSender 构造 QQ 投递器。
func NewQQSender(webhookURL, seed string) *QQSender {
	return &QQSender{webhookURL: webhookURL, seed: seed, client: http.DefaultClient}
}

type qqMessageReq struct {
	Content string `json:"content"`
}

func (s *QQSender) Send(ctx context.Context, msg Message) error {
	seed, err := im.ParseSeed(s.seed)
	if err != nil {
		return fmt.Errorf("imsender: qq parse seed: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return fmt.Errorf("imsender: qq seed length %d, want %d", len(seed), ed25519.SeedSize)
	}
	body, err := json.Marshal(qqMessageReq{Content: msg.Content})
	if err != nil {
		return err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), append([]byte(ts), body...))
	headers := map[string]string{
		"X-Signature-Ed25519":   base64.StdEncoding.EncodeToString(sig),
		"X-Signature-Timestamp": ts,
	}
	return doPost(ctx, s.client, s.webhookURL, body, headers)
}

// doPost 发送 JSON POST 请求，非 2xx 返回 error。
func doPost(ctx context.Context, client *http.Client, url string, body []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("imsender: webhook returned status %d", resp.StatusCode)
	}
	return nil
}

// appendQuery 以 ? 或 & 拼接 key=value 对（值不额外编码：sign 已由 im.Sign 转义）。
// kv 按 key1, value1, key2, value2 的顺序传入。
func appendQuery(rawURL string, kv ...string) string {
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	var b strings.Builder
	b.WriteString(rawURL)
	b.WriteString(sep)
	for i := 0; i+1 < len(kv); i += 2 {
		if i > 0 {
			b.WriteString("&")
		}
		b.WriteString(kv[i])
		b.WriteString("=")
		b.WriteString(kv[i+1])
	}
	return b.String()
}
