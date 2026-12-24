package antiad

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"menshen/internal/core"
	"menshen/internal/testutil"
)

func TestVeteranAdRequiresReview(t *testing.T) {
	clean := llmReplyDec(false, "none", "message", false, muteNone)
	promo := llmReplyDec(true, "promo", "account", true, muteForever)
	scam := llmReplyDec(true, "scam", "message", true, muteForever)
	for _, tc := range []struct {
		source, reply, verdict, action string
	}{
		{"systemone", clean, "clean", "none"},
		{"systemone", scam, "ad", "deleted_muted"},
		{"low", promo, "ad", "deleted"},
		{"fallback", promo, "ad", "deleted"},
		{"rule", clean, "clean", "none"},
		{"hash", clean, "clean", "none"},
		{"hash", promo, "ad", "deleted"},
		{"systemone", "{}", "error", "none"},
		{"rule", "{}", "error", "none"},
		{"hash", "{}", "error", "none"},
		{"systemone", "", "error", "none"},
		{"rule", "", "error", "none"},
		{"hash", "", "error", "none"},
	} {
		name := tc.source + "/" + tc.verdict
		if tc.reply == "" {
			name += "-no-model"
		}
		t.Run(name, func(t *testing.T) {
			bot, fake := testutil.NewTestBot(t, 1)
			testutil.EnableAntiad(t, bot, -100)
			setGlobal(t, bot, "antiad_short_mute", "1")
			if _, err := bot.Store.Write.Exec(`INSERT INTO group_members
				(chat_id,user_id,joined_at,first_seen,msg_count) VALUES (-100,42,1,1,500)`); err != nil {
				t.Fatal(err)
			}
			recordMessage(bot, -100, 1, 42, "昨天的消息", time.Now().Unix()-3600, "")
			msg := testutil.GroupMsg(-100, 42, 7, "讨论推广链接")
			initial := soReply("ad", 0.99, "scam", "message")
			switch tc.source {
			case "low":
				initial = soReply("ad", 0.05, "promo", "message")
			case "fallback":
				initial = "{}"
			case "rule":
				insertRule(t, bot, "测试规则", msg.Text, "scam", true, false)
			case "hash":
				rememberAdHash(bot, msg.Text, adVerdict{Kind: "scam", Confidence: 1}, 1)
			}
			var reviews atomic.Int32
			fakeAI(t, bot, func(writer http.ResponseWriter, req *http.Request) {
				if strings.HasSuffix(req.URL.Path, "/systemone") {
					if tc.source == "rule" || tc.source == "hash" {
						t.Error("规则或哈希命中不应再调用初判")
					}
					io.WriteString(writer, initial)
					return
				}
				reviews.Add(1)
				body, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(body), `\"established_member\":true`) {
					t.Error("复判缺少本群老成员标记")
				}
				if fake.CountCalls("deleteMessage")+fake.CountCalls("restrictChatMember") != 0 {
					t.Error("复判前不应删消息或禁言")
				}
				io.WriteString(writer, tc.reply)
			})
			if tc.reply == "" {
				setGlobal(t, bot, "antiad_llm_model", "")
			}
			HandleGroupMessage(bot, msg)
			waitIdle(t, bot)
			if tc.reply != "" && reviews.Load() != 1 {
				t.Errorf("复判应执行一次，实际 %d 次", reviews.Load())
			}
			verdict, action, reason := logRow(t, bot)
			if verdict != tc.verdict || action != tc.action {
				t.Fatalf("实际判定 %s/%s：%s", verdict, action, reason)
			}
			if fake.CountCalls("deleteMessages") != 0 || fake.CountCalls("banChatMember") != 0 {
				t.Error("不应连带删除或封禁")
			}
			if (fake.CountCalls("deleteMessage") > 0) != (tc.verdict == "ad") ||
				(fake.CountCalls("restrictChatMember") > 0) != (tc.action == "deleted_muted") {
				t.Error("实际处置与复判不符")
			}
			if verdict == "error" {
				if countRows(t, bot, `SELECT COUNT(*) FROM antiad_log WHERE so_verdict!='' AND llm_verdict=''`) != 1 {
					t.Error("复判失败时应保留初判原文，不伪造复判结论")
				}
				if _, found := lookupAdHash(bot, msg.Text); found != (tc.source == "hash") {
					t.Error("复判失败不应改变内容哈希")
				}
				if member, _ := loadMember(bot.Store, -100, 42); member.AdHits != 0 {
					t.Error("未确认的广告不应计入历史命中")
				}
			}
		})
	}
}

func TestVeteranReviewQueueUnavailable(t *testing.T) {
	bot, fake := testutil.NewTestBot(t, 1)
	fakeAI(t, bot, nil)
	withoutQueue := &core.Bot{Shared: bot.Shared, TG: fake}
	withoutQueue.SelfID.Store(bot.BotID())
	msg := testutil.GroupMsg(-100, 42, 7, "讨论推广链接")
	prior := adVerdict{IsAd: true, Decider: "systemone", Confidence: 1}
	reviewVeteranAd(withoutQueue, bot.Cache.Snap(), msg, testAdState(), prior, func(adVerdict) {
		t.Error("队列不可用时不应按初判处置")
	})
	if verdict, action, reason := logRow(t, bot); verdict != "error" || action != "none" || !strings.Contains(reason, "队列已满") {
		t.Errorf("队列不可用时应记录未处置：%s/%s %s", verdict, action, reason)
	}
}
