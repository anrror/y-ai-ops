package im

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
)

// Sign 钉钉自定义机器人加签：urlencode(base64(HmacSHA256(timestamp+"\n"+secret)))。
// timestamp 为毫秒级时间戳，secret 为机器人加签密钥。
func Sign(timestamp int64, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(h, "%d\n%s", timestamp, secret)
	b64 := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return url.QueryEscape(b64)
}
