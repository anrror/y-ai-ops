package httphandler

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"aiops/internal/im"
)

// wecomEncryptRe 从企微 XML 密文中提取 <Encrypt> 值。
var wecomEncryptRe = regexp.MustCompile(`<Encrypt>([^<]+)</Encrypt>`)

// handleWecom 处理企业微信回调：GET 为 URL 验证（echostr），POST 为消息。
func (s *Server) handleWecom(w http.ResponseWriter, r *http.Request) {
	// fail-closed：未配置验签 token 时拒绝，绝不无鉴权放行（方案 2.5 防伪底线）。
	if s.wecomToken == "" {
		http.Error(w, "wecom token not configured", http.StatusForbidden)
		return
	}

	q := r.URL.Query()
	msgSig := q.Get("msg_signature")
	timestamp := q.Get("timestamp")
	nonce := q.Get("nonce")

	// 时间戳防重放：超过 1 小时视为过期。
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || !s.freshTimestamp(ts, time.Hour) {
		http.Error(w, "stale timestamp", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodGet:
		echostr := q.Get("echostr")
		if !im.VerifySignature(s.wecomToken, timestamp, nonce, echostr, msgSig) {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		// 原样明文返回 echostr。
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, echostr)
		return

	case http.MethodPost:
		encrypt := q.Get("encrypt")
		if encrypt == "" {
			encrypt = extractEncrypt(r)
		}
		if !im.VerifySignature(s.wecomToken, timestamp, nonce, encrypt, msgSig) {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		// MVP：验签通过后返回 200 空响应，消息处理回调接口预留。
		w.WriteHeader(http.StatusOK)
		return

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// extractEncrypt 从请求体提取企微密文：JSON 的 encrypt 字段，或 XML 的 <Encrypt>。
func extractEncrypt(r *http.Request) string {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return ""
	}
	var obj struct {
		Encrypt string `json:"encrypt"`
	}
	if json.Unmarshal(body, &obj) == nil && obj.Encrypt != "" {
		return obj.Encrypt
	}
	if m := wecomEncryptRe.FindSubmatch(body); m != nil {
		return string(m[1])
	}
	return ""
}

// handleDingtalk 处理钉钉回调：验签（query 或 body 的 timestamp/sign）。
func (s *Server) handleDingtalk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	timestamp := r.URL.Query().Get("timestamp")
	sign := r.URL.Query().Get("sign")

	if timestamp == "" || sign == "" {
		var body struct {
			Timestamp string `json:"timestamp"`
			Sign      string `json:"sign"`
		}
		if b, err := io.ReadAll(r.Body); err == nil {
			_ = json.Unmarshal(b, &body)
		}
		if timestamp == "" {
			timestamp = body.Timestamp
		}
		if sign == "" {
			sign = body.Sign
		}
	}

	// 未配置 secret：fail-closed，拒绝（绝不无鉴权放行）。
	if s.dingtalkSecret == "" {
		http.Error(w, "dingtalk secret not configured", http.StatusForbidden)
		return
	}

	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || !s.freshTimestamp(ts/1000, time.Hour) {
		http.Error(w, "stale timestamp", http.StatusForbidden)
		return
	}
	if im.Sign(ts, s.dingtalkSecret) != sign {
		http.Error(w, "invalid signature", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// handleQQ 处理 QQ 回调：Ed25519 验签（body 或 header 的 seed/signature/message）。
func (s *Server) handleQQ(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}

	var cb struct {
		Seed      string `json:"seed"`
		Signature string `json:"signature"`
		Message   string `json:"message"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &cb)
	}

	seed := cb.Seed
	sigB64 := cb.Signature
	msg := cb.Message
	if seed == "" {
		seed = r.Header.Get("X-Ed25519-Seed")
	}
	if sigB64 == "" {
		sigB64 = r.Header.Get("X-Ed25519-Signature")
	}
	if msg == "" {
		msg = string(body)
	}

	if seed == "" || sigB64 == "" {
		http.Error(w, "missing signature material", http.StatusForbidden)
		return
	}

	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || !im.VerifyEd25519B64(seed, []byte(msg), sig) {
		http.Error(w, "invalid signature", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}
