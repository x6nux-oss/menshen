package antiad

import (
	"strings"
	"testing"
	"time"

	"menshen/internal/testutil"
)

// TestEnforceNeedsTestRun 固定从未跑过全库测试不许开强制这一不变量：
// last_fp 的默认 0 只代表没测出误封，不代表测过且干净。AI 直接
// 写库的候选即为此形态 —— 若能直接开强制，就绕过了防误封不变量。
func TestEnforceNeedsTestRun(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	res, err := b.Store.Write.Exec(`INSERT INTO ad_rules
		(name,pattern,category,note,source,enabled,enforce,last_fp,last_undone,
		 last_tested_at,created_at,created_by)
		VALUES ('r','未测词','','','ai',1,0,0,0,0,0,1)`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()

	err = SetRuleEnforce(b.Shared, id, true)
	if err == nil || !strings.Contains(err.Error(), "还没跑过全库测试") {
		t.Fatalf("没测过的规则开强制应被拒并说明原因，得到 %v", err)
	}

	if _, err := TestRuleByID(b.Shared, id); err != nil {
		t.Fatal(err)
	}
	if err := SetRuleEnforce(b.Shared, id, true); err != nil {
		t.Fatalf("测过且干净后应允许开强制，得到 %v", err)
	}
}

func TestRuleManagement(t *testing.T) {
	bot, _ := testutil.NewTestBot(t, 1)
	shared := bot.Shared
	id := insertRule(t, bot, "AI 规则", "办理贷款加微信", "scam", true, false)
	managed := func(want bool) {
		t.Helper()
		rules, err := ListRules(shared)
		if err != nil || len(rules) != 1 || rules[0].Source != "ai" || rules[0].AIManaged != want {
			t.Fatalf("期望 AI 来源、托管=%v，得到 %+v，err=%v", want, rules, err)
		}
	}
	managed(false)
	if err := SetRuleManaged(shared, id, true); err != nil {
		t.Fatal(err)
	}
	managed(true)
	if _, _, err := SaveRule(shared, 1, id, RuleInput{Name: "人工修订", Pattern: "办理贷款加微信"}); err != nil {
		t.Fatal(err)
	}
	managed(false)
	if err := SetRuleManaged(shared, id, true); err != nil {
		t.Fatal(err)
	}
	if err := SetRuleEnforce(shared, id, true); err != nil {
		t.Fatal(err)
	}
	managed(false)
	if err := SetRuleManaged(shared, id, true); err == nil {
		t.Fatal("强制规则不允许托管")
	}
	if err := SetRuleEnforce(shared, id, false); err != nil {
		t.Fatal(err)
	}
	if err := SetRuleManaged(shared, id, true); err != nil {
		t.Fatal(err)
	}
	if err := SetRuleEnabled(shared, id, false); err != nil {
		t.Fatal(err)
	}
	managed(false)
	if err := SetRuleManaged(shared, id, true); err == nil {
		t.Fatal("停用规则不允许托管")
	}
	if _, err := shared.Store.Write.Exec(`UPDATE ad_rules SET enabled=1,source='builtin' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if err := SetRuleManaged(shared, id, true); err == nil {
		t.Fatal("内置规则不允许托管")
	}
}

func TestRuleStaleWrites(t *testing.T) {
	bot, _ := testutil.NewTestBot(t, 1)
	id, old, err := SaveRule(bot.Shared, 1, 0, RuleInput{Name: "已测", Pattern: "旧正则"})
	if err != nil {
		t.Fatal(err)
	}
	writer := bot.Store.Write
	tx, err := writer.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	waits := writer.Stats().WaitCount
	done := make(chan error, 1)
	go func() { done <- SetRuleEnforce(bot.Shared, id, true) }()
	deadline := time.Now().Add(3 * time.Second)
	for writer.Stats().WaitCount == waits {
		if time.Now().After(deadline) {
			t.Fatal("开启强制未在写入前等待")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := tx.Exec(`UPDATE ad_rules SET pattern='合并后正则',last_tp=5 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("旧版规则的请求不应开启新版强制")
	}
	if err := writeRuleTest(bot.Shared, id, old); err == nil {
		t.Error("旧版复测结果不应写入新版")
	}
	rules, err := ListRules(bot.Shared)
	if err != nil || len(rules) != 1 || rules[0].Enforce || rules[0].LastTP != 5 {
		t.Fatalf("合并后状态被覆盖：%+v，err=%v", rules, err)
	}
}

func TestRuleRestoreRetiredSource(t *testing.T) {
	bot, _ := testutil.NewTestBot(t, 1)
	id := insertRule(t, bot, "已退役", "旧正则", "scam", false, false)
	if _, err := bot.Store.Write.Exec(`UPDATE ad_rules SET source='ai_retired' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	for _, state := range []struct {
		enabled bool
		source  string
	}{{false, "ai_retired"}, {true, "ai"}} {
		if err := SetRuleEnabled(bot.Shared, id, state.enabled); err != nil {
			t.Fatal(err)
		}
		rules, err := ListRules(bot.Shared)
		if err != nil || len(rules) != 1 || rules[0].Source != state.source || rules[0].AIManaged || rules[0].Enabled != state.enabled {
			t.Fatalf("启用=%v 时来源应为 %s 且未托管，得到 %+v，err=%v", state.enabled, state.source, rules, err)
		}
	}
}
