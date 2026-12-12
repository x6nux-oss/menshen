package antiad

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"menshen/internal/core"
)

func managedRule(t *testing.T, bot *core.Bot, pattern string) int64 {
	t.Helper()
	id := insertRule(t, bot, "贷款引流", pattern, "scam", true, false)
	if err := SetRuleManaged(bot.Shared, id, true); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRuleReviewAndMerge(t *testing.T) {
	const merged = `办理贷款(?:加微信|私聊)`
	var requests atomic.Int32
	bot := ruleAgentTestBot(t, func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		raw, _ := io.ReadAll(request.Body)
		if !strings.Contains(string(raw), "办理贷款加微信") || !strings.Contains(string(raw), "办理贷款私聊") || strings.Contains(string(raw), "人工保留") {
			t.Error("模型应同时看到待合并的旧正则，不应收到未托管的规则")
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Write([]byte(oaTextReply(`{"merge":[{"ids":[1,2],"pattern":"` + merged + `","reason":"相同贷款话术"}],"disable":[{"id":3,"reason":"误伤正常聊天"}]}`)))
	})
	managedRule(t, bot, "办理贷款加微信")
	managedRule(t, bot, "办理贷款私聊")
	managedRule(t, bot, "免费")
	insertRule(t, bot, "人工", "人工保留", "scam", true, false)
	for _, ad := range []string{"办理贷款加微信 经理", "办理贷款私聊 业务", "办理贷款加微信 快速放款"} {
		insertRuleAgentLog(t, bot, ad, "ad", "deleted", "scam")
	}
	insertRuleAgentLog(t, bot, "免费的教程", "clean", "none", "")
	AutoRuleReview(bot.Shared)
	if requests.Load() != 0 || RuleAgentStatus(nil)["running"] != false {
		t.Fatal("未开启自动审查时不能运行")
	}
	if err := bot.PutSetting("antiad_rule_review_auto", "1"); err != nil {
		t.Fatal(err)
	}
	AutoRuleReview(bot.Shared)
	status := waitRuleAgentDone(t, 10*time.Second)
	if status["review"] != true || status["error"] != "" || !strings.Contains(fmt.Sprint(status["result"]), "合并 1 组") {
		t.Fatalf("审查状态错误 %v", status)
	}
	rules, err := ListRules(bot.Shared)
	if err != nil || len(rules) != 4 || rules[0].Pattern != merged || rules[0].LastTP != 3 || !rules[0].Enabled ||
		rules[1].Enabled || rules[2].Enabled || !rules[3].Enabled || len(MatchRules(bot.Cache.Snap(), "办理贷款私聊")) != 1 {
		t.Fatalf("应应用模型给出的新正则，停用合并来源与误伤规则，保留未托管规则：%v %v", rules, err)
	}
	AutoRuleReview(bot.Shared)
	waitRuleAgentDone(t, 10*time.Second)
	if requests.Load() != 1 {
		t.Fatal("每天只审查一次，同一批的合并和审查共用一个请求")
	}
	if coveredByRule(bot.Cache.Snap().AdRules, "免费送礼") {
		t.Fatal("审查停用的宽泛规则不应继续覆盖新广告")
	}
}

func TestRuleReviewDetectsSparseFuzzyRule(t *testing.T) {
	bot := ruleAgentTestBot(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Write([]byte(oaTextReply(`{"merge":[],"disable":[]}`)))
	})
	managedRule(t, bot, "办理贷款加微信")
	managedRule(t, bot, `^高薪招聘私聊$`)
	for _, text := range []string{"办理贷款加微信 vx100", "办理贷款加微信 vx200", "办理贷款加微信 vx300", "高薪招聘私聊"} {
		insertRuleAgentLog(t, bot, text, "ad", "deleted", "scam")
	}
	if err := StartRuleReview(bot.Shared, 7); err != nil {
		t.Fatal(err)
	}
	status := waitRuleAgentDone(t, 10*time.Second)
	rules, err := ListRules(bot.Shared)
	if err != nil || rules[0].Enabled || !rules[1].Enabled || !strings.Contains(rules[0].Note, "精确") {
		t.Fatalf("模型没指出低样本模糊规则，也应停用并保留精确规则：%v %v %v", rules, status, err)
	}
}

func TestRuleReviewValidatesNewPattern(t *testing.T) {
	const first = "办理贷款加微信甲"
	const second = "办理贷款加微信乙"
	for _, sample := range []struct {
		pattern string
		accept  bool
	}{
		{`办理贷款加微信[甲乙]`, false},
		{`^办理贷款加微信甲$`, false},
		{`^办理贷款加微信甲$|^办理贷款加微信乙$|^办理贷款加微信丙$`, false},
		{`^办理贷款加微信甲$|^办理贷款加微信乙$`, true},
	} {
		t.Run(sample.pattern, func(t *testing.T) {
			pattern, _ := json.Marshal(sample.pattern)
			bot := ruleAgentTestBot(t, func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.Write([]byte(oaTextReply(`{"merge":[{"ids":[1,2],"pattern":` + string(pattern) + `,"reason":"精确合并"}],"disable":[]}`)))
			})
			for _, text := range []string{first, second} {
				managedRule(t, bot, exactRulePattern(text))
				insertRuleAgentLog(t, bot, text, "ad", "deleted", "scam")
			}
			insertRuleAgentLog(t, bot, "办理贷款加微信丙", "ad", "undone", "scam")
			if err := StartRuleReview(bot.Shared, 7); err != nil {
				t.Fatal(err)
			}
			status := waitRuleAgentDone(t, 10*time.Second)
			rules, err := ListRules(bot.Shared)
			if err != nil || len(rules) != 2 || rules[1].Enabled == sample.accept || !rules[0].Enabled ||
				(rules[0].Pattern == sample.pattern) != sample.accept || (!sample.accept && rules[0].Pattern != exactRulePattern(first)) {
				t.Fatalf("合并结果错误：%v %v %v", rules, status, err)
			}
		})
	}
}
