package alert

import "testing"

// TestSplitBySensitivity 验证 P0/P1 进 broadcast、P2/P3 进 private（方案 7.2.3 铁律）。
func TestSplitBySensitivity(t *testing.T) {
	conclusion := map[string]any{
		"cluster":      "prod",        // P0 可广播
		"root_cause":   "oom-killed",  // P1 可广播
		"config_value": "db.url=x",    // P2 仅私聊
		"password":     "secret-pass", // P3 仅私聊
	}

	broadcast, private := SplitBySensitivity(conclusion)

	if _, ok := broadcast["cluster"]; !ok {
		t.Errorf("P0 field cluster missing from broadcast: %+v", broadcast)
	}
	if _, ok := broadcast["root_cause"]; !ok {
		t.Errorf("P1 field root_cause missing from broadcast: %+v", broadcast)
	}
	if _, ok := broadcast["config_value"]; ok {
		t.Errorf("P2 field config_value leaked into broadcast: %+v", broadcast)
	}
	if _, ok := broadcast["password"]; ok {
		t.Errorf("P3 field password leaked into broadcast: %+v", broadcast)
	}
	if _, ok := private["config_value"]; !ok {
		t.Errorf("P2 field config_value missing from private: %+v", private)
	}
	if _, ok := private["password"]; !ok {
		t.Errorf("P3 field password missing from private: %+v", private)
	}
}

// TestSplitBySensitivityNested 验证嵌套 map 内的敏感字段被递归剥离。
func TestSplitBySensitivityNested(t *testing.T) {
	conclusion := map[string]any{
		"root_cause": "db down",
		"evidence": map[string]any{
			"cluster":     "prod", // P0 保留在 broadcast 内
			"db_password": "pw",   // P3 剥离到 private
		},
	}

	broadcast, private := SplitBySensitivity(conclusion)

	evidence, ok := broadcast["evidence"].(map[string]any)
	if !ok {
		t.Fatalf("evidence missing/not map in broadcast: %+v", broadcast)
	}
	if _, ok := evidence["cluster"]; !ok {
		t.Errorf("nested P0 field cluster missing: %+v", evidence)
	}
	if _, ok := evidence["db_password"]; ok {
		t.Errorf("nested P3 field db_password leaked into broadcast evidence: %+v", evidence)
	}
	if _, ok := private["evidence"]; !ok {
		t.Errorf("nested private evidence missing: %+v", private)
	}
}

// TestRenderCard 验证富化卡渲染按分级拆成两路。
func TestRenderCard(t *testing.T) {
	e := Enrichment{
		Conclusion: map[string]any{
			"root_cause": "high cpu",
			"api_key":    "sk-1234567890123456",
		},
	}
	broadcast, private := RenderCard(e)
	if _, ok := broadcast["api_key"]; ok {
		t.Errorf("api_key leaked into broadcast: %+v", broadcast)
	}
	if _, ok := private["api_key"]; !ok {
		t.Errorf("api_key missing from private: %+v", private)
	}
}
