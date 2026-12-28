package antiad

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"menshen/internal/core"
	"menshen/internal/store"
	"menshen/internal/tg"
)

// 内容白名单：管理员针对正常消息配置的判定前豁免。
//
// 两种类型：
//   - regex：对送检正文（judgingText，含按钮 / 链接 / via_bot 等渲染标注，
//     不含本群引用里的他人发言）做 RE2 正则匹配；
//   - inline_bot：对消息的 via_bot（内联消息来源 bot）按 username 或数字
//     user_id 精确匹配。
//
// 与用户白名单（ad_whitelist）同范围规则：bot_id=0 全平台，bot_id=N 该 bot；
// chat_id=0 该范围所有群，chat_id=M 只在该群；两者都为 0 表示所有群。
// 命中后直接放行，不送 AI、不匹配必封规则、不读内容哈希。

const contentPatternMax = 500

func normalizeContentWhite(kind, pattern string) (string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "inline", store.ContentWhiteInlineBot:
		kind = store.ContentWhiteInlineBot
	case store.ContentWhiteRegex:
	default:
		return "", "", core.Bad("白名单类型只能是 regex 或 inline_bot")
	}

	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return "", "", core.Bad("白名单内容不能为空")
	}
	if kind == store.ContentWhiteRegex {
		if len([]rune(pattern)) > contentPatternMax {
			return "", "", core.Bad("正则过长（最多 %d 个字符）", contentPatternMax)
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return "", "", core.Bad("正则无效：%v", err)
		}
		if re.MatchString("") {
			return "", "", core.Bad("正则不能匹配空文本（会放行所有消息）")
		}
		return kind, pattern, nil
	}

	pattern = strings.ToLower(strings.TrimPrefix(pattern, "@"))
	if pattern == "" || strings.ContainsAny(pattern, " \t\r\n") {
		return "", "", core.Bad("内联 bot 需填写 username 或数字 user_id")
	}
	if len([]rune(pattern)) > 64 {
		return "", "", core.Bad("内联 bot 标识过长")
	}
	return kind, pattern, nil
}

// AddContentWhitelist 新增或更新一条内容白名单并刷新快照。
func AddContentWhitelist(sh *core.Shared, botID, chatID int64, kind, pattern string,
	ttl time.Duration, byUID int64) error {

	kind, pattern, err := normalizeContentWhite(kind, pattern)
	if err != nil {
		return err
	}
	expires := int64(0)
	if ttl > 0 {
		expires = time.Now().Add(ttl).Unix()
	}
	_, err = sh.Store.Write.Exec(`INSERT INTO ad_content_whitelist
		(bot_id,chat_id,kind,pattern,expires_at,source,by_uid,created_at)
		VALUES (?,?,?,?,?,'content',?,?)
		ON CONFLICT(bot_id,chat_id,kind,pattern) DO UPDATE SET
		  expires_at=excluded.expires_at, source=excluded.source,
		  by_uid=excluded.by_uid, created_at=excluded.created_at`,
		botID, chatID, kind, pattern, expires, byUID, time.Now().Unix())
	if err != nil {
		return err
	}
	return sh.Cache.Reload()
}

// ContentWhitelistByID 按 id 读一条内容白名单，供删除前做权限判断。
func ContentWhitelistByID(sh *core.Shared, id int64) (store.ContentWhiteRec, bool) {
	var w store.ContentWhiteRec
	err := sh.Store.Read.QueryRow(`SELECT id,bot_id,chat_id,kind,pattern,
		expires_at,source,by_uid,created_at FROM ad_content_whitelist WHERE id=?`, id).
		Scan(&w.ID, &w.BotID, &w.ChatID, &w.Kind, &w.Pattern,
			&w.ExpiresAt, &w.Source, &w.ByUID, &w.CreatedAt)
	if err != nil {
		return store.ContentWhiteRec{}, false
	}
	return w, true
}

// RemoveContentWhitelist 按 id 删除一条内容白名单并刷新快照。
func RemoveContentWhitelist(sh *core.Shared, id int64) error {
	if _, err := sh.Store.Write.Exec(`DELETE FROM ad_content_whitelist WHERE id=?`, id); err != nil {
		return err
	}
	return sh.Cache.Reload()
}

// contentWhitelisted 报告这条消息是否命中当前 bot/群的某条内容白名单。
//
// 只做纯内存匹配，调用点在送检前；text 用 judgingText（与必封规则同一
// 口径，带按钮、链接与 via_bot 标注，但不把本群引用算到发言者头上）。
func contentWhitelisted(snap *store.Snapshot, botID, chatID int64, m *tg.Message,
	text string, now int64) bool {

	if snap == nil || m == nil {
		return false
	}
	for _, w := range snap.ContentWhitelist {
		if w.ExpiresAt != 0 && w.ExpiresAt <= now {
			continue
		}
		if w.BotID != 0 && w.BotID != botID {
			continue
		}
		if w.ChatID != 0 && w.ChatID != chatID {
			continue
		}
		switch w.Kind {
		case store.ContentWhiteInlineBot:
			if inlineBotMatches(w.Pattern, m.ViaBot) {
				return true
			}
		case store.ContentWhiteRegex:
			if w.Re != nil && w.Re.MatchString(text) {
				return true
			}
		}
	}
	return false
}

func inlineBotMatches(pattern string, bot *tg.TGUser) bool {
	if bot == nil {
		return false
	}
	p := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(pattern), "@"))
	if p == "" {
		return false
	}
	if bot.ID != 0 && strconv.FormatInt(bot.ID, 10) == p {
		return true
	}
	u := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(bot.Username), "@"))
	return u != "" && u == p
}
