package config

import "testing"

func TestDefault(t *testing.T) {
	c := Default()
	if c.ServerAddr != ":8080" || c.GrpcAddr != ":9090" || c.Tenant != "default" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestRedactedMasksSensitive(t *testing.T) {
	c := Config{
		LLMAPIKey:       "sk-secret",
		VaultToken:      "hvs.secret",
		WecomWebhook:    "https://qyapi.weixin.qq.com/secret",
		DingtalkWebhook: "https://oapi.dingtalk.com/secret",
		DingtalkSecret:  "SEC-signed-secret",
		DBDSN:           "postgres://u:p@host/db",
		ServerAddr:      ":8080",
	}
	r := c.Redacted()
	if r.LLMAPIKey != "***" || r.VaultToken != "***" || r.WecomWebhook != "***" ||
		r.DingtalkWebhook != "***" || r.DingtalkSecret != "***" || r.DBDSN != "***" {
		t.Fatalf("sensitive fields not redacted: %+v", r)
	}
	if r.ServerAddr != ":8080" {
		t.Fatalf("non-sensitive field should be preserved: %+v", r)
	}
}

func TestRedactedLeavesEmptyFieldsEmpty(t *testing.T) {
	c := Config{ServerAddr: ":8080"}
	r := c.Redacted()
	if r.LLMAPIKey != "" || r.VaultToken != "" {
		t.Fatalf("empty sensitive fields should stay empty: %+v", r)
	}
}
