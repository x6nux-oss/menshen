package panel

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"menshen/internal/antiad"
	"menshen/internal/testutil"
	"menshen/internal/tg"
)

// TestHandleWhiteDM：管理员私聊 /white <uid> 把人加进本 bot 的豁免名单。
func TestHandleWhiteDM(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)

	HandleWhiteDM(b, privMsg(777, "/white 555"), "/white 555")
	list := b.Cache.Snap().BotSettingInt64List(b.BotID(), "antiad_exempt_users")
	if !slices.Contains(list, int64(555)) {
		t.Fatalf("豁免名单里应有 555，得到 %v", list)
	}

	// 重复添加只提示，不报错。
	HandleWhiteDM(b, privMsg(777, "/white 555"), "/white 555")
	if got := b.Cache.Snap().BotSettingInt64List(b.BotID(), "antiad_exempt_users"); len(got) != 1 {
		t.Errorf("重复添加不该写两遍，得到 %v", got)
	}

	// 参数缺失给用法。
	HandleWhiteDM(b, privMsg(777, "/white"), "/white")
	fake := b.TG.(*testutil.FakeTG)
	if last := fake.LastCall("sendMessage"); last == nil ||
		!strings.Contains(fmt.Sprint(last["text"]), "用法") {
		t.Errorf("缺参数应回用法，得到 %v", last)
	}
}

// TestHandleWhiteDMRejectsOtherAdminsBot：次管只能改自己名下 bot 的
// 豁免名单，对别人的 bot 一律拒绝（否则等于为其开放漏判途径）。
func TestHandleWhiteDMRejectsOtherAdminsBot(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	if err := b.AddAdmin(888, "测试次管", 777); err != nil {
		t.Fatal(err)
	}
	fake := b.TG.(*testutil.FakeTG)

	HandleWhiteDM(b, privMsg(888, "/white 555"), "/white 555")

	if got := b.Cache.Snap().BotSettingInt64List(b.BotID(), "antiad_exempt_users"); len(got) != 0 {
		t.Fatalf("次管不该能改他人 bot 的豁免名单，得到 %v", got)
	}
	if last := fake.LastCall("sendMessage"); last == nil ||
		!strings.Contains(fmt.Sprint(last["text"]), "只能管理") {
		t.Errorf("应回权限提示，得到 %v", last)
	}
}

// TestShowBotExemptListsWhitelistAndRemoves：豁免页同时列出白名单行，
// 并且能逐条移除。
func TestShowBotExemptListsWhitelistAndRemoves(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	fake := b.TG.(*testutil.FakeTG)
	if _, err := b.Store.Write.Exec(`INSERT INTO ad_whitelist
		(bot_id,chat_id,user_id,expires_at,source,by_uid,created_at)
		VALUES (?, -100, 555, ?, 'appeal', 1, 0)`,
		b.BotID(), time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if err := b.Cache.Reload(); err != nil {
		t.Fatal(err)
	}

	showBotExempt(b, 777, 0, b.BotID())
	last := fake.LastCall("sendMessage")
	text := fmt.Sprint(last["text"])
	if !strings.Contains(text, "白名单") || !strings.Contains(text, "555") {
		t.Fatalf("豁免页应列出白名单行:\n%s", text)
	}

	HandleAdminCallback(b, &tg.CallbackQuery{
		ID: "cb", Data: fmt.Sprintf("a:mb:%d:wd:-100:555", b.BotID()),
		From: &tg.TGUser{ID: 777},
		Message: &tg.Message{MessageID: 5,
			Chat: &tg.Chat{ID: 777, Type: "private"}},
	})
	var n int
	b.Store.Read.QueryRow(`SELECT COUNT(*) FROM ad_whitelist
		WHERE user_id=555`).Scan(&n)
	if n != 0 {
		t.Errorf("wd 回调应删掉白名单行，还剩 %d", n)
	}
}

func TestGroupWhiteListedOncePerVisibleChat(t *testing.T) {
	registry, bot := testutil.NewTestRegistry(t, dispatch)
	if err := bot.AddAdmin(888, "次管", 777); err != nil {
		t.Fatal(err)
	}
	other, fake := testutil.AddRegistryBot(t, registry, bot.Shared, 43, 888)
	testutil.EnableAntiad(t, bot, -100)
	testutil.EnableAntiad(t, other, -100)
	testutil.EnableAntiad(t, bot, -200)
	antiad.HandleAdwCommand(bot, testutil.ChatConfOf(t, bot, -100),
		testutil.GroupMsg(-100, 777, 1, "/white 555"), "555")
	antiad.HandleAdwCommand(bot, testutil.ChatConfOf(t, bot, -200),
		testutil.GroupMsg(-200, 777, 2, "/white 666"), "666")

	showBotExempt(other, 777, 0, other.BotID())
	last := fake.LastCall("sendMessage")
	text := fmt.Sprint(last["text"])
	if !strings.Contains(text, "555") || !strings.Contains(text, "群内 /white") ||
		!strings.Contains(text, "永久") || strings.Contains(text, "666") || strings.Contains(text, "全平台") {
		t.Errorf("应只显示本机器人所在群的永久白名单：%s", text)
	}
	if strings.Contains(fmt.Sprint(last["reply_markup"]), ":wd:") {
		t.Error("群内白名单不能使用普通白名单移除按钮")
	}
	rows := miniWhitelistRows(bot.Shared, 777, true)
	if len(rows) != 2 {
		t.Errorf("同群多个机器人应只显示一条群内白名单：%v", rows)
	} else if rows[0]["user_id"] != int64(555) || rows[0]["chat_id"] != int64(-100) ||
		rows[0]["chat"] != "测试群" || rows[0]["source"] != "group_white" || rows[0]["expires_at"] != int64(0) {
		t.Errorf("缺少群内加白的用户、群或来源：%v", rows)
	}
	if err := antiad.AddWhitelist(bot.Shared, other.BotID(), -100, 7777, 0, "adw", 888); err != nil {
		t.Fatal(err)
	}
	if rows := miniWhitelistRows(bot.Shared, 888, false); len(rows) != 1 || rows[0]["user_id"] != int64(7777) {
		t.Errorf("次管仅登记群号不能查看群内加白，保留普通白名单：%v", rows)
	}
	HandleAdminCallback(other, cb(888, "a:mb:43:ex"))
	text = fmt.Sprint(fake.LastCall("editMessageText")["text"])
	if strings.Contains(text, "555") || !strings.Contains(text, "7777") {
		t.Errorf("次管不能凭群号读取群内白名单：%s", text)
	}
	groupCallback := cb(777, "a:mb:43:ex")
	groupCallback.Message.Chat = &tg.Chat{ID: -100, Type: "supergroup"}
	before := fake.CountCalls("editMessageText")
	HandleAdminCallback(other, groupCallback)
	if fake.CountCalls("editMessageText") != before {
		t.Error("名单只应展示在管理员本人私聊")
	}
}

func TestGroupWhiteLongListPages(t *testing.T) {
	_, bot := testutil.NewTestRegistry(t, dispatch)
	testutil.EnableAntiad(t, bot, -100)
	if _, err := bot.Store.Write.Exec(`WITH RECURSIVE ids(uid) AS (
		VALUES(10001) UNION ALL SELECT uid+1 FROM ids WHERE uid<10120)
		INSERT INTO group_members(chat_id,user_id,first_seen,whitelisted) SELECT -100,uid,0,1 FROM ids`); err != nil {
		t.Fatal(err)
	}
	fake := bot.TG.(*testutil.FakeTG)
	callback := "a:mb:" + itoa(bot.BotID()) + ":ex"
	HandleAdminCallback(bot, cb(777, callback))
	first := fake.LastCall("editMessageText")
	if len([]rune(fmt.Sprint(first["text"]))) > 4096 || !strings.Contains(fmt.Sprint(first["reply_markup"]), callback+":2") {
		t.Fatal("长名单应分页并提供下一页按钮")
	}
	HandleAdminCallback(bot, cb(777, callback+":2"))
	second := fake.LastCall("editMessageText")
	if strings.Contains(fmt.Sprint(second["text"]), "10001") || !strings.Contains(fmt.Sprint(second["reply_markup"]), callback+":1") {
		t.Error("下一页不应重复首页条目，并应能返回上一页")
	}
}

// TestManagedBotsClauseFiltersSubAdmin：次级管理员只看得到自己 bot 的记录。
func TestManagedBotsClauseFiltersSubAdmin(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	testutil.RegisterTestBot(t, b.Shared, testToken2, 43, 888)
	if err := b.AddAdmin(888, "测试次管", 777); err != nil {
		t.Fatal(err)
	}

	if where, _ := managedBotsClause(b, 777); where != "" {
		t.Errorf("主管理员不该有过滤，得到 %q", where)
	}
	where, args := managedBotsClause(b, 888)
	if !strings.Contains(where, "bot_id IN") || len(args) != 1 || args[0].(int64) != 43 {
		t.Errorf("次管应只过滤到自己的 bot，得到 %q %v", where, args)
	}
	if where, _ := managedBotsClause(b, 999); where != " AND 0" {
		t.Errorf("名下没有 bot 时应查不到任何记录，得到 %q", where)
	}
}

// TestShowUserLogsRendersAndPages：/user 列表按用户过滤并渲染。
func TestShowUserLogsRendersAndPages(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	fake := b.TG.(*testutil.FakeTG)
	if _, err := b.Store.Write.Exec(`INSERT INTO antiad_log
		(chat_id,user_id,message_id,text,verdict,confidence,decider,ad_kind,
		 action,reason,prompt_tokens,completion_tokens,quota_cost,created_at,bot_id,user_name)
		VALUES (-100,555,900,'广告','ad',0.9,'llm','scam','deleted_muted','',
		0,0,0,?,?, '昵称')`, time.Now().Unix(), b.BotID()); err != nil {
		t.Fatal(err)
	}

	ShowUserLogs(b, 777, 777, 555)

	last := fake.LastCall("sendMessage")
	text := fmt.Sprint(last["text"])
	if !strings.Contains(text, "555") || !strings.Contains(text, "#1") {
		t.Errorf("列表应包含用户与记录号:\n%s", text)
	}
	if kb := fmt.Sprint(last["reply_markup"]); !strings.Contains(kb, "a:ad:rec:") {
		t.Errorf("列表项应带记录卡片按钮: %s", kb)
	}
}
