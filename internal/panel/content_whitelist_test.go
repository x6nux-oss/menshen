package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"menshen/internal/testutil"
)

func TestMiniContentWhitelistCRUD(t *testing.T) {
	env := newMiniEnv(t)
	sh := env.sh
	init := env.adminInit()
	call := func(body map[string]any) *httptest.ResponseRecorder {
		return miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "whitelist", body)
	}

	if w := call(map[string]any{
		"action": "add_content", "bot_id": testutil.TestBotID, "chat_id": -100,
		"kind": "inline_bot", "pattern": "@demoHelperBot", "hours": 24,
	}); w.Code != http.StatusOK {
		t.Fatalf("添加内联 bot 白名单应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	rows := sh.Cache.Snap().ContentWhitelist
	if len(rows) != 1 || rows[0].Kind != "inline_bot" ||
		rows[0].Pattern != "demohelperbot" || rows[0].ExpiresAt <= time.Now().Unix() {
		t.Fatalf("快照里的内容白名单不对：%+v", rows)
	}

	if w := call(map[string]any{
		"action": "add_content", "bot_id": 0, "chat_id": 0,
		"kind": "regex", "pattern": "公告.*",
	}); w.Code != http.StatusOK {
		t.Fatalf("添加全局正则白名单应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	for _, pattern := range []string{"(", ".*"} {
		w := call(map[string]any{
			"action": "add_content", "bot_id": testutil.TestBotID, "chat_id": 0,
			"kind": "regex", "pattern": pattern,
		})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "error") {
			t.Errorf("非法正则 %q 应返回 400 错误，得到 %d：%s", pattern, w.Code, w.Body.String())
		}
	}

	w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "state", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("state 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var st struct {
		ContentWhitelist []struct {
			ID      int64  `json:"id"`
			BotID   int64  `json:"bot_id"`
			ChatID  int64  `json:"chat_id"`
			Kind    string `json:"kind"`
			Pattern string `json:"pattern"`
		} `json:"content_whitelist"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.ContentWhitelist) != 2 {
		t.Fatalf("state 应下发 2 条内容白名单，得到 %+v", st.ContentWhitelist)
	}
	var target int64
	for _, row := range st.ContentWhitelist {
		if row.Pattern == "demohelperbot" {
			target = row.ID
		}
	}
	if target == 0 {
		t.Fatalf("state 缺少内联 bot 白名单行：%+v", st.ContentWhitelist)
	}
	if w := call(map[string]any{"action": "remove_content", "id": target}); w.Code != http.StatusOK {
		t.Fatalf("删除内容白名单应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	if len(sh.Cache.Snap().ContentWhitelist) != 1 {
		t.Errorf("删除后快照应剩 1 条，得到 %+v", sh.Cache.Snap().ContentWhitelist)
	}

	// 次级管理员不能写全平台内容白名单。
	if err := sh.AddAdmin(200, "次管", 777); err != nil {
		t.Fatal(err)
	}
	subInit := signInitData(t, testutil.TestToken, map[string]string{
		"auth_date": strconv.FormatInt(env.now, 10), "user": `{"id":200}`})
	w = miniDo(t, env.h, testutil.TestToken, subInit, testutil.TestBotID, "whitelist",
		map[string]any{
			"action": "add_content", "bot_id": 0, "chat_id": 0,
			"kind": "regex", "pattern": "普通内容",
		})
	if w.Code != http.StatusForbidden {
		t.Errorf("次级管理员写全平台白名单应 403，得到 %d：%s", w.Code, w.Body.String())
	}
}

func TestMiniLogactUndo(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, nil)
	sh := b.Shared
	testutil.EnableAntiad(t, b, -100)
	fake := b.TG.(*testutil.FakeTG)
	env := &miniTestEnv{t: t, h: MiniAppHandler(sh), now: time.Now().Unix()}
	init := env.adminInit()

	res, err := sh.Store.Write.Exec(`INSERT INTO antiad_log
		(bot_id,chat_id,user_id,message_id,text,verdict,confidence,decider,
		 ad_kind,action,reason,created_at)
		VALUES (?,?,?,?,'一条正常内联消息','ad',0.95,'llm','porn_bait','deleted_muted','误判',?)`,
		testutil.TestBotID, -100, 999, 7, env.now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	// 故意写一个与正文重算结果不同的哈希：识图/编辑后的记录真实存在这种情况，
	// 撤销必须按 log_id 兜底删除。
	if _, err := sh.Store.Write.Exec(`INSERT INTO ad_hashes
		(bot_id,hash,log_id,kind,confidence,hits,created_at,last_hit_at)
		VALUES (?,?,?,?,?,0,?,?)`, testutil.TestBotID, "different-from-text", id, "porn_bait", 0.95, env.now, env.now); err != nil {
		t.Fatal(err)
	}
	if _, err := sh.Store.Write.Exec(`INSERT INTO group_members
		(chat_id,user_id,joined_at,first_seen,msg_count,last_msg_at,ad_hits,whitelisted)
		VALUES (-100,999,0,0,1,0,1,0)`); err != nil {
		t.Fatal(err)
	}

	w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "logact",
		map[string]any{"id": id, "action": "undo"})
	if w.Code != http.StatusOK {
		t.Fatalf("标记为非广告应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var out struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || !strings.Contains(out.Note, "已标记为非广告") {
		t.Errorf("响应应说明已标记为非广告：%+v", out)
	}
	var action, verdict string
	sh.Store.Read.QueryRow(`SELECT action,verdict FROM antiad_log WHERE id=?`, id).
		Scan(&action, &verdict)
	if action != "undone" || verdict != "ad" {
		t.Errorf("应保留 verdict=ad 并改判 action=undone，得到 action=%q verdict=%q", action, verdict)
	}
	var hashes int
	sh.Store.Read.QueryRow(`SELECT COUNT(*) FROM ad_hashes WHERE log_id=?`, id).Scan(&hashes)
	if hashes != 0 {
		t.Errorf("标记为非广告后应撤掉内容哈希，剩 %d 条", hashes)
	}
	var hits int
	sh.Store.Read.QueryRow(`SELECT ad_hits FROM group_members WHERE chat_id=-100 AND user_id=999`).Scan(&hits)
	if hits != 0 {
		t.Errorf("标记为非广告后应回退命中数，得到 %d", hits)
	}
	if last := fake.LastCall("restrictChatMember"); last == nil ||
		last["user_id"].(float64) != 999 {
		t.Errorf("应解除该用户禁言，得到 %v", last)
	}

	// 已标记为误判的旧记录若还残留哈希，再次标记也必须清掉（幂等修复）。
	if _, err := sh.Store.Write.Exec(`INSERT INTO ad_hashes
		(bot_id,hash,log_id,kind,confidence,hits,created_at,last_hit_at)
		VALUES (?,?,?,?,?,0,?,?)`, testutil.TestBotID, "stale-hash", id, "porn_bait", 0.95, env.now, env.now); err != nil {
		t.Fatal(err)
	}
	if w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "logact",
		map[string]any{"id": id, "action": "undo"}); w.Code != http.StatusOK {
		t.Errorf("已标记过的记录再次 undo 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	sh.Store.Read.QueryRow(`SELECT COUNT(*) FROM ad_hashes WHERE log_id=?`, id).Scan(&hashes)
	if hashes != 0 {
		t.Errorf("再次标记应清掉残留哈希，剩 %d 条", hashes)
	}

	// 正常记录不该被标成非广告。
	res, err = sh.Store.Write.Exec(`INSERT INTO antiad_log
		(bot_id,chat_id,user_id,message_id,text,verdict,confidence,decider,
		 action,reason,created_at)
		VALUES (?,?,?,?,'日常闲聊','clean',0,'llm','none','正常',?)`,
		testutil.TestBotID, -100, 888, 8, env.now)
	if err != nil {
		t.Fatal(err)
	}
	cleanID, _ := res.LastInsertId()
	if w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "logact",
		map[string]any{"id": cleanID, "action": "undo"}); w.Code != http.StatusBadRequest {
		t.Errorf("正常记录标记为非广告应 400，得到 %d：%s", w.Code, w.Body.String())
	}
}
