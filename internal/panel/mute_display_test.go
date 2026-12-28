package panel

import (
	"encoding/json"
	"net/http"
	"testing"

	"menshen/internal/testutil"
)

// TestMiniLogDetailReportsActualMuteDuration：Mini App 与桌面端共用 log/logs
// 接口，必须带回实际禁言时长和按它渲染的 action_label，页面才能与 bot 消息
// 保持一致。
func TestMiniLogDetailReportsActualMuteDuration(t *testing.T) {
	env := newMiniEnv(t)
	init := env.adminInit()
	insert := func(text string, muteMinutes int64) int64 {
		res, err := env.sh.Store.Write.Exec(`INSERT INTO antiad_log
			(bot_id,chat_id,user_id,message_id,text,verdict,confidence,decider,
			 ad_kind,action,mute_minutes,reason,created_at)
			VALUES (?,?,?,?,?,'ad',0.9,'llm','scam','deleted_muted',?,'判定',?)`,
			testutil.TestBotID, -100, 555, 1, text, muteMinutes, env.now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	shortID := insert("限时广告", 5)
	permID := insert("永久广告", 0)

	cases := []struct {
		id      int64
		minutes float64
		label   string
	}{
		{shortID, 5, "删除消息 + 禁言 5 分钟"},
		{permID, 0, "删除消息 + 永久禁言"},
	}
	for _, c := range cases {
		w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "log",
			map[string]any{"id": c.id})
		if w.Code != http.StatusOK {
			t.Fatalf("log 详情应 200，得到 %d：%s", w.Code, w.Body.String())
		}
		var out struct {
			MuteMinutes float64 `json:"mute_minutes"`
			ActionLabel string  `json:"action_label"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.MuteMinutes != c.minutes || out.ActionLabel != c.label {
			t.Errorf("记录 #%d：mute_minutes=%v action_label=%q，期望 %v / %q",
				c.id, out.MuteMinutes, out.ActionLabel, c.minutes, c.label)
		}
	}

	w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "logs",
		map[string]any{"verdict": "deleted"})
	if w.Code != http.StatusOK {
		t.Fatalf("logs 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var list struct {
		Logs []struct {
			ID          int64   `json:"id"`
			MuteMinutes float64 `json:"mute_minutes"`
			ActionLabel string  `json:"action_label"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, row := range list.Logs {
		seen[row.ID] = true
		if row.ID == shortID && (row.MuteMinutes != 5 || row.ActionLabel != "删除消息 + 禁言 5 分钟") {
			t.Errorf("列表里的限时记录不对：%+v", row)
		}
		if row.ID == permID && (row.MuteMinutes != 0 || row.ActionLabel != "删除消息 + 永久禁言") {
			t.Errorf("列表里的永久记录不对：%+v", row)
		}
	}
	if !seen[shortID] || !seen[permID] {
		t.Errorf("列表应包含两条记录，得到 %v", seen)
	}
}

// TestMiniLogReportsReleasedPenalty：已人工解除的记录在列表/详情/用户页
// 都要显示已解除，不能仍像生效中的处罚。
func TestMiniLogReportsReleasedPenalty(t *testing.T) {
	env := newMiniEnv(t)
	init := env.adminInit()
	res, err := env.sh.Store.Write.Exec(`INSERT INTO antiad_log
		(bot_id,chat_id,user_id,message_id,text,verdict,confidence,decider,
		 ad_kind,action,mute_minutes,lifted_at,reason,created_at)
		VALUES (?,?,?,?,?,'ad',0.9,'llm','scam','deleted_muted',5,123,'判定',?)`,
		testutil.TestBotID, -100, 555, 1, "已解除广告", env.now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	want := "已解除限制（原处置：删除消息 + 禁言 5 分钟）"

	w := miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "log",
		map[string]any{"id": id})
	if w.Code != http.StatusOK {
		t.Fatalf("log 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var detail struct {
		LiftedAt    float64 `json:"lifted_at"`
		ActionLabel string  `json:"action_label"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.LiftedAt != 123 || detail.ActionLabel != want {
		t.Errorf("详情应返回 lifted_at/action_label，得到 %+v", detail)
	}

	w = miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "logs",
		map[string]any{"verdict": "deleted"})
	if w.Code != http.StatusOK {
		t.Fatalf("logs 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var list struct {
		Logs []struct {
			ID          int64   `json:"id"`
			LiftedAt    float64 `json:"lifted_at"`
			ActionLabel string  `json:"action_label"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Logs) != 1 || list.Logs[0].ID != id ||
		list.Logs[0].LiftedAt != 123 || list.Logs[0].ActionLabel != want {
		t.Errorf("列表中的已解除记录不对：%+v", list.Logs)
	}

	w = miniDo(t, env.h, testutil.TestToken, init, testutil.TestBotID, "user",
		map[string]any{"user_id": 555, "filter": "all", "page": 1})
	if w.Code != http.StatusOK {
		t.Fatalf("user 应 200，得到 %d：%s", w.Code, w.Body.String())
	}
	var user struct {
		Logs []struct {
			ID          int64  `json:"id"`
			ActionLabel string `json:"action_label"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if len(user.Logs) != 1 || user.Logs[0].ID != id || user.Logs[0].ActionLabel != want {
		t.Errorf("用户页中的已解除记录不对：%+v", user.Logs)
	}
}

// TestManualMuteClearsLifted：已解除记录上重新禁言成功后，不能继续显示已解除。
func TestManualMuteClearsLifted(t *testing.T) {
	b, _ := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	id := seedLog(t, b, 42, "广告原文", "deleted_muted")
	if _, err := b.Store.Write.Exec(`UPDATE antiad_log SET lifted_at=123 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	HandleAdminCallback(b, cb(1, "a:ad:mute:"+itoa(id)))
	var liftedAt, muteMinutes int64
	var action string
	if err := b.Store.Read.QueryRow(`SELECT action, lifted_at, mute_minutes
		FROM antiad_log WHERE id=?`, id).Scan(&action, &liftedAt, &muteMinutes); err != nil {
		t.Fatal(err)
	}
	if action != "deleted_muted" || muteMinutes != 5 || liftedAt != 0 {
		t.Errorf("重新禁言后应为 deleted_muted/5/lifted_at=0，得到 %q/%d/%d",
			action, muteMinutes, liftedAt)
	}
}

// TestManualConfirmRecordsActualPenalty：点「确认正确」时删除失败、禁言成功，
// 流水不能仍停留在原 alerted 标签，也不能声称删过。
func TestManualConfirmRecordsActualPenalty(t *testing.T) {
	b, fake := testutil.NewTestBot(t, 1)
	testutil.EnableAntiad(t, b, -100)
	if err := b.PutBotSetting(b.BotID(), "antiad_mute_minutes", "5"); err != nil {
		t.Fatal(err)
	}
	fake.Resp["deleteMessage"] = `{"ok":false,"error_code":400,` +
		`"description":"Bad Request: message can't be deleted"}`
	id := seedLog(t, b, 42, "广告原文", "alerted")
	HandleAdminCallback(b, cb(1, "a:ad:ok:"+itoa(id)))
	var action string
	var muteMinutes int64
	if err := b.Store.Read.QueryRow(`SELECT action, mute_minutes
		FROM antiad_log WHERE id=?`, id).Scan(&action, &muteMinutes); err != nil {
		t.Fatal(err)
	}
	if action != "muted" || muteMinutes != 5 {
		t.Errorf("确认正确后应按实际记 muted/5，得到 %q/%d", action, muteMinutes)
	}
}
