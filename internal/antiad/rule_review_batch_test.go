package antiad

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"menshen/internal/core"
)

func TestRuleReviewBatchIncomplete(t *testing.T) {
	var calls atomic.Int32
	var shared atomic.Pointer[core.Shared]
	checkUnchanged := func() {
		t.Helper()
		var active int
		err := shared.Load().Store.Read.QueryRow(`SELECT COUNT(*) FROM ad_rules WHERE enabled=1 AND ai_managed=1`).Scan(&active)
		if err != nil || active != 33 {
			t.Errorf("审查未全部提交，33 条规则都应保持启用和托管，得到 %d，err=%v", active, err)
		}
	}
	bot := ruleAgentTestBot(t, func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			Messages []struct {
				CallID  string `json:"tool_call_id"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		results := map[string]string{}
		for _, message := range body.Messages {
			results[message.CallID] = message.Content
		}
		writer.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			writer.Write([]byte(oaToolCallReply("read1", "review_rules", map[string]any{})))
		case 2:
			if !strings.Contains(results["read1"], "风险词32") || strings.Contains(results["read1"], "风险词33") {
				t.Error("第一批应只包含前 32 条规则")
			}
			writer.Write([]byte(oaToolCallReply("submit1", "submit_review", map[string]any{
				"batch": 1, "disable": []any{}, "merge": []any{},
			})))
		case 3:
			checkUnchanged()
			writer.Write([]byte(oaToolCallReply("read2", "review_rules", map[string]any{})))
		default:
			if results["submit1"] == "" || !strings.Contains(results["read2"], "风险词33") {
				t.Error("同一 Agent 应保留第一批提交结果并读取第二批")
			}
			if results["read1"] != "" {
				t.Error("提交后的样本正文不应随下一批重复发送")
			}
			writer.Write([]byte(oaTextReply("提前结束审查。")))
		}
	})
	shared.Store(bot.Shared)
	for index := 1; index <= 33; index++ {
		managedRule(t, bot, fmt.Sprintf("风险词%02d", index))
	}
	if err := StartRuleReview(bot.Shared, 7); err != nil {
		t.Fatal(err)
	}
	status := waitRuleAgentDone(t, 10*time.Second)
	if calls.Load() != 4 || status["error"] == "" {
		t.Fatalf("未提交第二批即结束应报错：请求 %d 次，状态 %v", calls.Load(), status)
	}
	checkUnchanged()
}
