package antiad

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"menshen/internal/core"
	"menshen/internal/store"
	"menshen/internal/tg"
)

// ---- 内容哈希：消息级广告的内容再出现时跳过初判 ----
//
// 多号轮番刷同一段模板是最常见的刷屏形态，每条都送检既消耗额度又慢。
// 判成消息本身就是广告（scope=message）且要删的，记下内容哈希；
// 同样的内容再出现时不占送检额度，新人先删，老成员等复判——
// 后来者的资料与资历未判过，沿用当初那条的禁言会误判。
//
// 只记消息级：账号级广告的正文可能极短。按 bot 隔离：一个租户
// 的误判不该删到别人的群里。撤销有两条路：命中后复判判为正常，管理员点`误判`。

// deciderHash 标记只凭内容哈希、没有复判模型结论的判定。
const deciderHash = "hash"

// adHashRec 是 ad_hashes 的一行。
type adHashRec struct {
	LogID      int64
	Kind       string
	Confidence float64
}

// adHashKey 是内容的指纹。空白归一：多一个空格、换一行就能绕过的哈希没有意义。
// 先按流水的原文上限截断，误判时才能拿流水里的原文算回同一个哈希。
func adHashKey(text string) string {
	norm := strings.Join(strings.Fields(core.TruncateRunes(text, adTextLimit)), " ")
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:16])
}

// rememberAdHash 记下（或刷新）这段内容。
func rememberAdHash(b *core.Bot, text string, v adVerdict, logID int64) {
	now := time.Now().Unix()
	if _, err := b.Store.Write.Exec(`INSERT INTO ad_hashes
		(bot_id,hash,log_id,kind,confidence,hits,created_at,last_hit_at)
		VALUES (?,?,?,?,?,0,?,?)
		ON CONFLICT(bot_id,hash) DO UPDATE SET last_hit_at=excluded.last_hit_at`,
		b.BotID(), adHashKey(text), logID, v.Kind, v.Confidence, now, now); err != nil {
		slog.Error("反广告：记录内容哈希失败", "err", err)
	}
}

// lookupAdHash 查这段内容是否已判为消息级广告。
func lookupAdHash(b *core.Bot, text string) (adHashRec, bool) {
	var r adHashRec
	err := b.Store.Read.QueryRow(`SELECT log_id,kind,confidence FROM ad_hashes
		WHERE bot_id=? AND hash=?`, b.BotID(), adHashKey(text)).
		Scan(&r.LogID, &r.Kind, &r.Confidence)
	return r, err == nil
}

// forgetAdHash 撤掉这段内容的哈希。
func forgetAdHash(b *core.Bot, text string) {
	if _, err := b.Store.Write.Exec(`DELETE FROM ad_hashes WHERE bot_id=? AND hash=?`,
		b.BotID(), adHashKey(text)); err != nil {
		slog.Error("反广告：撤销内容哈希失败", "err", err)
	}
}

// ForgetAdHash 供面板的`误判`使用，text 是流水里的原文。
func ForgetAdHash(b *core.Bot, text string) { forgetAdHash(b, text) }

// forgetAdHashForRecord 撤销一条判定对应的内容哈希。
//
// 不能只按 r.Text 重算：识图会改写 m.Vision，编辑消息也可能让流水 text 与
// 判广告时用于记哈希的 hashText 不同；log_id 是同一行的稳定关联，按它兜底
// 才能保证「标记为非广告」后相同内容不会继续被哈希命中直接删除。
func forgetAdHashForRecord(b *core.Bot, text string, logID int64) {
	forgetAdHash(b, text)
	if logID == 0 {
		return
	}
	if _, err := b.Store.Write.Exec(`DELETE FROM ad_hashes WHERE bot_id=? AND log_id=?`,
		b.BotID(), logID); err != nil {
		slog.Error("反广告：按记录撤销内容哈希失败", "log", logID, "err", err)
	}
}

// hashHit 处理命中哈希的消息，跑在判定 worker 上。
func hashHit(b *core.Bot, snap *store.Snapshot, conf store.BotChat, m *tg.Message,
	state adState, h adHashRec, text string) {

	b.Store.Write.Exec(`UPDATE ad_hashes SET hits=hits+1, last_hit_at=?
		WHERE bot_id=? AND hash=?`, time.Now().Unix(), b.BotID(), adHashKey(text))

	note := fmt.Sprintf("（与 #%d 内容相同）", h.LogID)
	// 年龄轴要用的入群时间缺了时按需补一次（查到即入库，之后不再查）。
	if m.Chat != nil {
		ensureJoinAge(b, m.Chat.ID, &state.Sender)
	}
	v := adVerdict{IsAd: true, Confidence: h.Confidence, Kind: h.Kind, Scope: "message",
		Decider: deciderHash, Reason: note}
	newbie := isNewbie(b, snap, state.Sender)
	pre := adAction{Delete: newbie}
	var preNote string
	if newbie {
		preNote = ApplyAction(b, m, pre, conf.Dryrun)
	}

	finish := func(v adVerdict) {
		if v.Decider != deciderHash {
			v.Reason = note + v.Reason
		}
		actOnVerdict(b, snap, conf, m, state.Sender, v, pre, preNote, "")
		if !v.IsAd {
			// 复判说不是广告：这段内容不该再被当成广告直接删。
			forgetAdHash(b, text)
		}
	}
	if hasLLM(b, snap) {
		enrichSender(b, &state.Sender)
	} else if newbie {
		finish(v)
		return
	}
	if !newbie {
		reviewVeteranAd(b, snap, m, state, v, finish)
		return
	}
	if !b.AdReview(func() { finish(review(b, snap, state, v, llmSystemPrompt)) }) {
		slog.Warn("反广告：复判队列已满，命中哈希只删不罚", "chat", m.Chat.ID, "uid", m.From.ID)
		finish(v)
	}
}
