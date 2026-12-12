package core_test

import (
	"errors"
	"testing"

	"menshen/internal/core"
	"menshen/internal/testutil"
)

func ptr[T any](v T) *T { return &v }

// TestChatOps：新群默认演练；空标题不覆盖已有标题；补丁只改出现的字段；
// punish 越界是给操作者看的错误。
func TestChatOps(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	sh, bot := b.Shared, testutil.TestBotID

	if err := sh.AddChat(bot, -100, "群A", ""); err != nil {
		t.Fatal(err)
	}
	c, ok := sh.Cache.Snap().ChatConf(bot, -100)
	if !ok || !c.Enabled || !c.Dryrun || c.GroupAlert || c.Title != "群A" {
		t.Fatalf("新群应为启用+演练、标题群A，得到 %+v", c)
	}
	if err := sh.AddChat(bot, -100, "", ""); err != nil {
		t.Fatal(err)
	}
	if c, _ := sh.Cache.Snap().ChatConf(bot, -100); c.Title != "群A" {
		t.Fatalf("空标题不该覆盖已有标题，得到 %q", c.Title)
	}

	n, err := sh.UpdateChats(bot, []int64{-100, -999},
		core.ChatPatch{Dryrun: ptr(false), Punish: ptr(int64(1))})
	if err != nil || n != 1 {
		t.Fatalf("UpdateChats = %d, %v；应只命中名下的 1 个群", n, err)
	}
	c, _ = sh.Cache.Snap().ChatConf(bot, -100)
	if c.Dryrun || c.Punish != 1 || !c.Enabled {
		t.Fatalf("补丁应只改 dryrun 与 punish，得到 %+v", c)
	}

	_, err = sh.UpdateChats(bot, []int64{-100}, core.ChatPatch{Punish: ptr(int64(2))})
	var op *core.OpError
	if !errors.As(err, &op) {
		t.Fatalf("punish 越界应返回 OpError，得到 %v", err)
	}

	if err := sh.RemoveChat(bot, -100); err != nil {
		t.Fatal(err)
	}
	if _, ok := sh.Cache.Snap().ChatConf(bot, -100); ok {
		t.Fatal("移除后群配置仍在")
	}
}

func TestUpdateChatsAtomic(t *testing.T) {
	bot, _ := testutil.NewTestBot(t, 1)
	ids := []int64{-101, -100}
	for _, id := range ids {
		if err := bot.AddChat(bot.BotID(), id, "演练群", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bot.Store.Write.Exec(`CREATE TRIGGER reject_update BEFORE UPDATE ON bot_chats
		WHEN OLD.chat_id = -100 BEGIN SELECT RAISE(ABORT, '写入失败'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := bot.UpdateChats(bot.BotID(), ids, core.ChatPatch{Dryrun: ptr(false)}); err == nil {
		t.Fatal("应返回写入错误")
	}
	var changed int
	if err := bot.Store.Read.QueryRow(`SELECT COUNT(*) FROM bot_chats WHERE dryrun=0`).Scan(&changed); err != nil || changed != 0 {
		t.Fatalf("批量更新失败后不应有群退出演练：%d, %v", changed, err)
	}
}

// TestAddChatRejectsMainBot：主 bot 不入群，任何入口都不能给它加生效群。
func TestAddChatRejectsMainBot(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	testutil.RegisterMainTestBot(t, b.Shared, testutil.TestToken, testutil.TestBotID, 1)
	var op *core.OpError
	if err := b.Shared.AddChat(testutil.TestBotID, -100, "", ""); !errors.As(err, &op) {
		t.Fatalf("给主 bot 加群应被拒，得到 %v", err)
	}
}
