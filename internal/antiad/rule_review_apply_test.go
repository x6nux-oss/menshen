package antiad

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"menshen/internal/testutil"
)

func TestApplyReviewedRules(t *testing.T) {
	bot, _ := testutil.NewTestBot(t, 1)
	if _, err := bot.Store.Write.Exec(`INSERT INTO ad_rules
		(name,pattern,category,note,enabled,ai_managed,hits,last_matched,last_tp)
		VALUES ('规则一','贷款直办','scam','旧备注',1,1,3,100,1),
		       ('规则二','办理贷款','scam',?,1,1,5,200,1)`, strings.Repeat("旧", 300)); err != nil {
		t.Fatal(err)
	}
	list := func() []RuleRow {
		rows, err := ListRules(bot.Shared)
		if err != nil || len(rows) != 2 {
			t.Fatalf("读取规则失败：%v，%v", err, rows)
		}
		return rows
	}
	before := list()
	stop := reviewedRuleChange{original: before[0], reason: "重复覆盖"}
	const pattern = `(?:贷款直办|办理贷款)加微信`
	merge := reviewedRuleChange{original: before[1], replacement: pattern, reason: "同类合并",
		result: RuleTestResult{Pattern: pattern, TP: 4, Scanned: 20, AdsTotal: 6,
			Kinds: []RuleKindStat{{Kind: "scam", Total: 6, Matched: 4}}}}
	changes := []reviewedRuleChange{stop, merge}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := applyReviewedRules(ctx, bot.Shared, changes); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后应停止写入，得到 %v", err)
	}
	for name, alter := range map[string]func(*reviewedRuleChange){
		"管理员改过备注": func(change *reviewedRuleChange) { change.original.Note = "过期备注" },
		"重复 ID":   func(change *reviewedRuleChange) { change.original = stop.original },
		"已有正则": func(change *reviewedRuleChange) {
			change.replacement, change.result.Pattern = "贷款直办", "贷款直办"
		},
		"无效正则":   func(change *reviewedRuleChange) { change.replacement, change.result.Pattern = "[", "[" },
		"复测版本不符": func(change *reviewedRuleChange) { change.result.Pattern = "其他版本" },
		"误封":     func(change *reviewedRuleChange) { change.result.FP++ },
		"已撤销":    func(change *reviewedRuleChange) { change.result.Undone++ },
		"零命中":    func(change *reviewedRuleChange) { change.result.TP = 0 },
	} {
		bad := merge
		alter(&bad)
		if err := applyReviewedRules(t.Context(), bot.Shared, []reviewedRuleChange{stop, bad}); err == nil || !reflect.DeepEqual(before, list()) {
			t.Fatalf("%s 应使整批回滚，得到 %v", name, err)
		}
	}
	for _, update := range []string{"enabled=0", "enforce=1", "ai_managed=0", "source='builtin'"} {
		if _, err := bot.Store.Write.Exec(`UPDATE ad_rules SET `+update+` WHERE id=?`, merge.original.ID); err != nil {
			t.Fatal(err)
		}
		changed := list()
		if err := applyReviewedRules(t.Context(), bot.Shared, changes); err == nil || !reflect.DeepEqual(changed, list()) {
			t.Fatalf("审查期间变更 %s 应保留管理员操作并回滚整批，得到 %v", update, err)
		}
		if _, err := bot.Store.Write.Exec(`UPDATE ad_rules SET enabled=1,enforce=0,ai_managed=1,source='ai' WHERE id=?`, merge.original.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := applyReviewedRules(t.Context(), bot.Shared, changes); err != nil {
		t.Fatal(err)
	}
	rows := list()
	stopped, merged := rows[0], rows[1]
	if stopped.Enabled || stopped.AIManaged || stopped.Pattern != stop.original.Pattern || stopped.LastTP != 1 ||
		!strings.Contains(stopped.Note, stop.reason) || !strings.HasSuffix(stopped.Note, stop.original.Note) {
		t.Errorf("停用应解除托管并保留原始记录：%+v", stopped)
	}
	if !merged.Enabled || !merged.AIManaged || merged.Enforce || merged.Pattern != pattern || merged.ID != merge.original.ID ||
		merged.Name != merge.original.Name || merged.Category != merge.original.Category || merged.Hits != 5 || merged.LastMatched != 200 ||
		merged.LastTP != 4 || merged.LastScanned != 20 || merged.LastTestedAt == 0 || merged.LastAdsTotal != 6 || len(merged.LastKinds) != 1 ||
		len([]rune(merged.Note)) != 300 || !strings.Contains(merged.Note, merge.reason) || !strings.Contains(merged.Note, merge.original.Pattern) ||
		!strings.Contains(merged.Note, fmt.Sprintf("#%d", merge.original.ID)) {
		t.Errorf("合并后元数据、复测结果或备注不正确：%+v", merged)
	}
	if hits := MatchRules(bot.Cache.Snap(), "贷款直办加微信"); len(hits) != 1 || hits[0].ID != merged.ID {
		t.Errorf("提交后快照未生效：%v", hits)
	}
}
