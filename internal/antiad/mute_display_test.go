package antiad

import (
	"strings"
	"testing"
	"time"

	"menshen/internal/testutil"
)

// TestMuteDurationRecordedAndRendered：正式禁言时长服从 bot 设置并原样
// 落库、执行与展示。设置 1 小时时，即使复判给 forever，也不能变成永久。
func TestMuteDurationRecordedAndRendered(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "60"); err != nil {
		t.Fatal(err)
	}
	fakeAIWith(t, b, soReply("ad", 0.88, "scam", "message"),
		llmReplyDec(true, "scam", "message", true, muteForever))

	msg := testutil.GroupMsg(-100, 42, 7, "日入过万 私聊")
	HandleGroupMessage(b, msg)
	waitIdle(t, b)

	var id, muteMinutes int64
	var action string
	if err := b.Store.Read.QueryRow(`SELECT id,action,mute_minutes FROM antiad_log
		ORDER BY id DESC LIMIT 1`).Scan(&id, &action, &muteMinutes); err != nil {
		t.Fatal(err)
	}
	if action != "deleted_muted" || muteMinutes != 60 {
		t.Fatalf("应记录实际禁言 60 分钟，得到 action=%q mute_minutes=%d", action, muteMinutes)
	}
	row, ok := LoadAdLog(b.Store, id)
	if !ok {
		t.Fatal("LoadAdLog 失败")
	}
	text, _ := RenderAdRecord(b, row)
	if !strings.Contains(text, "删除消息 + 禁言 1 小时") {
		t.Errorf("记录卡片应显示实际禁言时长:\n%s", text)
	}
	if strings.Contains(text, "处置: 删除消息 + 永久禁言") ||
		strings.Contains(text, "处置: 永久禁言") {
		t.Errorf("记录卡片的处置行不应写永久禁言:\n%s", text)
	}

	// 复判意见是永久禁言，但最终动作受老成员豁免变成只删：群内提示必须
	// 写实际执行的「删除消息」，不能照抄模型意见。
	v := adVerdict{IsAd: true, Planned: true, Delete: true, Mute: muteForever,
		Kind: "scam", Decider: "llm"}
	act := adAction{Delete: true, Alert: true, Name: "deleted"}
	brief, _ := renderAdAlertBrief(b, msg, v, act, "", id, false)
	if !strings.Contains(brief, "已删除") || strings.Contains(brief, "永久禁言") {
		t.Errorf("群内提示应按实际动作渲染:\n%s", brief)
	}

	// 复判给永久意见但 bot 设置 60 分钟：群内提示必须显示实际 1 小时。
	act2 := adAction{Delete: true, Mute: true, Alert: true, Name: "deleted_muted"}
	brief2, _ := renderAdAlertBrief(b, msg, v, act2, "", id, false)
	if !strings.Contains(brief2, "删除消息 + 禁言 1 小时") || strings.Contains(brief2, "永久禁言") {
		t.Errorf("群内提示应显示实际 60 分钟:\n%s", brief2)
	}

	// 临时禁言的 5 分钟仍原样渲染，不套用正式禁言时长。
	act3 := adAction{Delete: true, Mute: true, Temp: true, Alert: true, Name: "deleted_muted"}
	brief3, _ := renderAdAlertBrief(b, msg, v, act3, "", id, false)
	if !strings.Contains(brief3, "删除消息 + 禁言 5 分钟") {
		t.Errorf("群内提示应显示实际临时禁言 5 分钟:\n%s", brief3)
	}

	// 实际请求应是限时 1 小时（带未来 until_date），而不是永久。
	mutes := fake.Calls("restrictChatMember")
	if len(mutes) == 0 {
		t.Fatal("应当禁言")
	}
	until, _ := mutes[len(mutes)-1]["until_date"].(float64)
	delta := int64(until) - time.Now().Unix()
	if delta < 55*60 || delta > 65*60 {
		t.Errorf("限时禁言应在 1 小时左右，得到 %d 秒（%v）", delta, mutes[len(mutes)-1])
	}
}

// TestPlannedMuteSettingZeroIsPermanent：禁言时长设为 0 时才是永久禁言，
// 即使复判只给了 5 分钟意见也按设置执行。
func TestPlannedMuteSettingZeroIsPermanent(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "0"); err != nil {
		t.Fatal(err)
	}
	fakeAIWith(t, b, soReply("ad", 0.88, "scam", "message"),
		llmReplyDec(true, "scam", "message", true, muteShort))

	HandleGroupMessage(b, testutil.GroupMsg(-100, 43, 8, "永久禁言广告"))
	waitIdle(t, b)

	var action string
	var muteMinutes int64
	if err := b.Store.Read.QueryRow(`SELECT action,mute_minutes FROM antiad_log
		ORDER BY id DESC LIMIT 1`).Scan(&action, &muteMinutes); err != nil {
		t.Fatal(err)
	}
	if action != "deleted_muted" || muteMinutes != 0 {
		t.Fatalf("应记录永久禁言 mute_minutes=0，得到 action=%q mute=%d", action, muteMinutes)
	}
	mutes := fake.Calls("restrictChatMember")
	if len(mutes) == 0 {
		t.Fatal("应当禁言")
	}
	if _, has := mutes[len(mutes)-1]["until_date"]; has {
		t.Errorf("永久禁言不应带 until_date: %v", mutes[len(mutes)-1])
	}
}

// TestGbanDoesNotShortenPermanentMute：联封是判定之后异步扇出的。它原本会
// 按群设置 5 分钟重发 restrictChatMember，把刚落的永久禁言覆盖成 5 分钟。
// 现在必须保留更重的永久禁言，并把实际时长写进 gban_muted 流水。
func TestGbanDoesNotShortenPermanentMute(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	// 刚落下一条永久禁言。
	logAd(b, testutil.GroupMsg(-100, 555, 1, "广告"), adVerdict{IsAd: true,
		Kind: "scam", Decider: "llm"}, "deleted_muted", "", 0)

	conf := testutil.ChatConfOf(t, b, -100)
	fake.Reset()
	act, minutes, ok, desc := gbanApply(b, conf, 555)
	if !ok || act != "mute" || minutes != 0 {
		t.Fatalf("联封应沿用永久禁言，得到 act=%q minutes=%d ok=%v desc=%q",
			act, minutes, ok, desc)
	}
	mutes := fake.Calls("restrictChatMember")
	if len(mutes) == 0 {
		t.Fatal("联封应执行禁言")
	}
	if _, has := mutes[len(mutes)-1]["until_date"]; has {
		t.Errorf("现有永久禁言不能被联封降级成限时: %v", mutes[len(mutes)-1])
	}

	gbanLogAction(b, -100, 555, act, minutes)
	var loggedAction string
	var loggedMinutes int64
	if err := b.Store.Read.QueryRow(`SELECT action,mute_minutes FROM antiad_log
		WHERE action='gban_muted' ORDER BY id DESC LIMIT 1`).Scan(&loggedAction, &loggedMinutes); err != nil {
		t.Fatal(err)
	}
	if loggedAction != "gban_muted" || loggedMinutes != 0 {
		t.Errorf("gban_muted 应记录实际永久禁言，得到 %q %d", loggedAction, loggedMinutes)
	}
}

// TestFailedDeleteDoesNotClaimMessageDeleted：删除失败时流水与页面必须按
// 实际成功的部分记录（只禁言），不能仍显示「删除消息 + 禁言」；失败原因与
// 补删按钮所需的 note 仍要保留。
func TestFailedDeleteDoesNotClaimMessageDeleted(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	fake.Resp["deleteMessage"] = `{"ok":false,"error_code":400,` +
		`"description":"Bad Request: message can't be deleted"}`
	fakeAIWith(t, b, soReply("ad", 0.88, "scam", "message"),
		llmReplyDec(true, "scam", "message", true, muteShort))

	HandleGroupMessage(b, testutil.GroupMsg(-100, 42, 7, "日入过万 私聊"))
	waitIdle(t, b)

	var id, muteMinutes int64
	var action, reason string
	if err := b.Store.Read.QueryRow(`SELECT id,action,mute_minutes,reason FROM antiad_log
		ORDER BY id DESC LIMIT 1`).Scan(&id, &action, &muteMinutes, &reason); err != nil {
		t.Fatal(err)
	}
	if action != "muted" || muteMinutes != 5 {
		t.Fatalf("删除失败+禁言成功应记为 muted/5，得到 action=%q minutes=%d reason=%q",
			action, muteMinutes, reason)
	}
	if !strings.Contains(reason, noteDeleteFailed) {
		t.Errorf("失败原因不应丢失: %q", reason)
	}
	row, ok := LoadAdLog(b.Store, id)
	if !ok {
		t.Fatal("LoadAdLog 失败")
	}
	text, _ := RenderAdRecord(b, row)
	if strings.Contains(text, "处置: 删除消息") || strings.Contains(text, "处置: 已删除") {
		t.Errorf("删除失败时记录卡片的处置不能写删除:\n%s", text)
	}
	if !strings.Contains(text, "处置: 禁言 5 分钟") {
		t.Errorf("记录卡片应显示实际禁言:\n%s", text)
	}
}

// TestRecordCardShowsLiftedPenalty：人工解除后的记录不能再显示成仍在生效的
// 禁言/封禁，页面其他地方统一通过 ActionLabelForRecord 渲染。
func TestRecordCardShowsLiftedPenalty(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	id := logAd(b, testutil.GroupMsg(-100, 555, 1, "广告"),
		adVerdict{IsAd: true, Confidence: 0.9, Kind: "scam", Decider: "llm"},
		"deleted_muted", "", 5)
	if _, err := b.Store.Write.Exec(`UPDATE antiad_log SET lifted_at=? WHERE id=?`, 123, id); err != nil {
		t.Fatal(err)
	}
	row, ok := LoadAdLog(b.Store, id)
	if !ok || row.LiftedAt != 123 {
		t.Fatalf("LoadAdLog 应带出 lifted_at，得到 %+v", row)
	}
	text, _ := RenderAdRecord(b, row)
	if !strings.Contains(text, "已解除限制（原处置：删除消息 + 禁言 5 分钟）") {
		t.Errorf("记录卡片应显示已解除及原处置:\n%s", text)
	}
}

// TestActualActionFromFailures 覆盖删除/禁言/封禁失败后的实际动作名。
func TestActualActionFromFailures(t *testing.T) {
	cases := []struct {
		name string
		act  adAction
		note string
		want string
	}{
		{"删失败禁言成", adAction{Delete: true, Mute: true, Name: "deleted_muted"},
			noteDeleteFailed + ": x", "muted"},
		{"禁言失败只删", adAction{Delete: true, Mute: true, Name: "deleted_muted"},
			noteMuteFailed + ": x", "deleted"},
		{"删禁都败", adAction{Delete: true, Mute: true, Name: "deleted_muted"},
			noteDeleteFailed + ": x; " + noteMuteFailed + ": y", "none"},
		{"删失败封禁成", adAction{Delete: true, Ban: true, Name: "deleted_banned"},
			noteDeleteFailed + ": x", "banned"},
		{"封禁失败只删", adAction{Delete: true, Ban: true, Name: "deleted_banned"},
			noteBanFailed + ": x", "deleted"},
		{"无需禁言", adAction{Delete: true, Mute: true, Name: "deleted_muted"},
			noteMuteMootPrefix + "对方已处于禁言状态", "deleted"},
	}
	for _, c := range cases {
		if got := actualAction(c.act, c.note).Name; got != c.want {
			t.Errorf("%s: got %q, 期望 %q", c.name, got, c.want)
		}
	}
}

// TestFirstNoteDoesNotClaimFailedPreAction：行动作失败时流水理由不能写成
// 已删除/已临时禁言。
func TestFirstNoteDoesNotClaimFailedPreAction(t *testing.T) {
	pre := adAction{Delete: true, Mute: true, Temp: true}
	note := firstNote(pre, noteDeleteFailed+": x", false)
	if strings.Contains(note, "删除消息") || !strings.Contains(note, "临时禁言 5 分钟") {
		t.Errorf("删除失败时只应记临时禁言，得到 %q", note)
	}
	note = firstNote(pre, noteMuteFailed+": x", false)
	if !strings.Contains(note, "删除消息") || strings.Contains(note, "临时禁言") {
		t.Errorf("禁言失败时只应记删除，得到 %q", note)
	}
}

// TestGbanKeepsLongerRemainingMute：现有更长的限时禁言也不能被较短的群
// 设置缩短。
func TestGbanKeepsLongerRemainingMute(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	logAd(b, testutil.GroupMsg(-100, 556, 1, "广告"), adVerdict{IsAd: true,
		Kind: "scam", Decider: "llm"}, "deleted_muted", "", 60)

	conf := testutil.ChatConfOf(t, b, -100)
	fake.Reset()
	act, minutes, ok, _ := gbanApply(b, conf, 556)
	if !ok || act != "mute" || minutes < 55 {
		t.Fatalf("联封不应缩短现有 60 分钟禁言，得到 %d 分钟", minutes)
	}
	mutes := fake.Calls("restrictChatMember")
	if len(mutes) == 0 {
		t.Fatal("联封应执行禁言")
	}
	if _, has := mutes[len(mutes)-1]["until_date"]; !has {
		t.Errorf("限时禁言应带 until_date: %v", mutes[len(mutes)-1])
	}
}
