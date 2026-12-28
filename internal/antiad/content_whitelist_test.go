package antiad

import (
	"testing"
	"time"

	"menshen/internal/store"
	"menshen/internal/testutil"
	"menshen/internal/tg"
)

func TestContentWhitelistValidation(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	bad := []struct {
		kind, pattern string
	}{
		{"", "x"},
		{"regex", ""},
		{"regex", "("},
		{"regex", ".*"},
		{"regex", "a*"},
		{"inline_bot", ""},
		{"inline_bot", "@"},
		{"inline_bot", "a b"},
	}
	for _, c := range bad {
		if err := AddContentWhitelist(b.Shared, b.BotID(), -100, c.kind, c.pattern,
			time.Hour, 1); err == nil {
			t.Errorf("AddContentWhitelist(%q,%q) 应拒绝", c.kind, c.pattern)
		}
	}
	if err := AddContentWhitelist(b.Shared, b.BotID(), -100, "inline_bot",
		"@demoHelperBot", time.Hour, 1); err != nil {
		t.Fatalf("合法内联 bot 白名单应写入: %v", err)
	}
	rows := b.Cache.Snap().ContentWhitelist
	if len(rows) != 1 || rows[0].Kind != store.ContentWhiteInlineBot ||
		rows[0].Pattern != "demohelperbot" {
		t.Fatalf("快照中的内容白名单不对: %+v", rows)
	}
}

func TestContentWhitelistSkipsRegexAndInlineBot(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	soN, llmN := fakeAIWith(t, b,
		soReply("ad", 0.99, "porn_bait", "message"),
		llmReply(true, 0.99, "porn_bait", "message"))

	if err := AddContentWhitelist(b.Shared, b.BotID(), -100, "regex",
		`值班是\s+张三`, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := AddContentWhitelist(b.Shared, b.BotID(), -100, "inline_bot",
		"@demoHelperBot", 0, 1); err != nil {
		t.Fatal(err)
	}

	// 正则命中：含本地识图 / 按钮 / 隐藏链接的整段送检文本都不送 AI。
	regexMsg := testutil.GroupMsg(-100, 555, 101,
		"晨会通知\n今天值班是 张三·示例")
	HandleGroupMessage(b, regexMsg)
	waitIdle(t, b)
	if soN.Load() != 0 || llmN.Load() != 0 {
		t.Fatalf("内容白名单命中不该调用 AI，so=%d llm=%d", soN.Load(), llmN.Load())
	}
	if n := fake.CountCalls("deleteMessage"); n != 0 {
		t.Fatalf("内容白名单命中不该删消息，deleteMessage=%d", n)
	}
	if n := countRows(t, b, `SELECT COUNT(*) FROM antiad_log`); n != 0 {
		t.Fatalf("内容白名单命中不该产生判定流水，得到 %d 条", n)
	}

	// 内联 bot 命中：即使正文完全不同也按 via_bot 放行。
	inlineMsg := testutil.GroupMsg(-100, 556, 102, "普通内联卡片")
	inlineMsg.ViaBot = &tg.TGUser{ID: 123456789, Username: "demoHelperBot", IsBot: true}
	HandleGroupMessage(b, inlineMsg)
	waitIdle(t, b)
	if soN.Load() != 0 || llmN.Load() != 0 {
		t.Fatalf("内联 bot 白名单命中不该调用 AI，so=%d llm=%d", soN.Load(), llmN.Load())
	}
}

func TestContentWhitelistScopeAndExpiry(t *testing.T) {
	snap := &store.Snapshot{
		ContentWhitelist: []store.ContentWhiteRec{
			{ID: 1, BotID: 42, ChatID: -100, Kind: store.ContentWhiteInlineBot,
				Pattern: "demohelperbot", ExpiresAt: time.Now().Add(time.Hour).Unix()},
		},
	}
	m := &tg.Message{ViaBot: &tg.TGUser{Username: "DemoHelperBot"}}
	now := time.Now().Unix()
	if !contentWhitelisted(snap, 42, -100, m, "", now) {
		t.Error("同 bot 同群的 via_bot 应命中")
	}
	if contentWhitelisted(snap, 42, -200, m, "", now) {
		t.Error("别的群不该命中 chat_id 限定的白名单")
	}
	if contentWhitelisted(snap, 43, -100, m, "", now) {
		t.Error("别的 bot 不该命中 bot_id 限定的白名单")
	}
	if contentWhitelisted(snap, 42, -100, m, "", now+2*3600) {
		t.Error("过期内容白名单不该命中")
	}
	// 数字 user_id 也能作为 inline_bot 的标识。
	snap.ContentWhitelist[0].Pattern = "123456789"
	if !contentWhitelisted(snap, 42, -100,
		&tg.Message{ViaBot: &tg.TGUser{ID: 123456789}}, "", now) {
		t.Error("inline_bot 应按数字 user_id 匹配")
	}
}
