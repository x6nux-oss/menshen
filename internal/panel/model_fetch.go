package panel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"menshen/internal/antiad"
	"menshen/internal/core"
	"menshen/internal/tg"
)

// Telegram 面板的模型选择：先向上游拉取模型列表，再用内联按钮选。
// callback_data 只有 64 字节，放不下完整模型 ID，因此列表在进程内按短
// token 缓存，按钮只带 token 与下标。缓存 10 分钟过期，重启后失效。
const (
	modelChoicePageSize = 10
	modelChoiceTTL      = 10 * time.Minute
	modelChoiceFetchTTL = 15 * time.Second
)

type modelChoiceList struct {
	upstreamID int64
	upstream   string
	models     []string
	expires    time.Time
}

var (
	modelChoiceLists  sync.Map // token -> *modelChoiceList
	modelChoiceSerial atomic.Uint64
)

func storeModelChoices(upID int64, upstreamName string, models []string) string {
	now := time.Now()
	modelChoiceLists.Range(func(k, v any) bool {
		if l, ok := v.(*modelChoiceList); ok && now.After(l.expires) {
			modelChoiceLists.Delete(k)
		}
		return true
	})
	var b [8]byte
	token := ""
	if _, err := rand.Read(b[:]); err == nil {
		token = hex.EncodeToString(b[:])
	} else {
		token = fmt.Sprintf("m%x", modelChoiceSerial.Add(1))
	}
	modelChoiceLists.Store(token, &modelChoiceList{
		upstreamID: upID, upstream: upstreamName, models: models,
		expires: now.Add(modelChoiceTTL),
	})
	return token
}

func loadModelChoices(token string) (*modelChoiceList, bool) {
	v, ok := modelChoiceLists.Load(token)
	if !ok {
		return nil, false
	}
	l := v.(*modelChoiceList)
	if time.Now().After(l.expires) {
		modelChoiceLists.Delete(token)
		return nil, false
	}
	return l, true
}

// fetchAndShowModelChoices 在后台拉取上游模型列表并渲染选择按钮。
// 上游可能很慢，不能阻塞 bot 的更新处理。
func fetchAndShowModelChoices(b *core.Bot, chatID, msgID, upID int64, upName string) {
	ctx, cancel := context.WithTimeout(context.Background(), modelChoiceFetchTTL)
	defer cancel()
	models, err := antiad.ListUpstreamModels(ctx, b.Shared, upID)
	if err != nil {
		b.EditOrSend(chatID, msgID,
			"❌ 获取上游 <code>"+html.EscapeString(upName)+"</code> 的模型列表失败：\n"+
				html.EscapeString(err.Error()),
			tg.InlineKB(
				[][2]string{{"🔄 重试", fmt.Sprintf("a:md:newu:%d", upID)}},
				[][2]string{{"◀️ 返回", "a:md"}},
			))
		return
	}
	if len(models) == 0 {
		b.EditOrSend(chatID, msgID,
			"⚠️ 上游 <code>"+html.EscapeString(upName)+"</code> 没有返回任何可用模型。\n"+
				"请检查该上游的 base_url、api_key 与渠道类型。",
			tg.InlineKB(
				[][2]string{{"🔄 重试", fmt.Sprintf("a:md:newu:%d", upID)}},
				[][2]string{{"◀️ 返回", "a:md"}},
			))
		return
	}
	token := storeModelChoices(upID, upName, models)
	showModelChoices(b, chatID, msgID, token, 1)
}

// showModelChoices 渲染指定页的上游模型列表。
func showModelChoices(b *core.Bot, chatID, msgID int64, token string, page int) {
	list, ok := loadModelChoices(token)
	if !ok {
		b.EditOrSend(chatID, msgID,
			"模型列表已过期，请重新选择上游获取。",
			tg.InlineKB(
				[][2]string{{"◀️ 重新选择上游", "a:md:new"}},
				[][2]string{{"◀️ 返回", "a:md"}},
			))
		return
	}
	total := len(list.models)
	pages := (total + modelChoicePageSize - 1) / modelChoicePageSize
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	start := (page - 1) * modelChoicePageSize
	end := min(start+modelChoicePageSize, total)

	var sb strings.Builder
	fmt.Fprintf(&sb, "🤖 <b>新增模型</b>\n上游：<code>%s</code>（共 %d 个模型）\n\n请选择模型 ID：",
		html.EscapeString(list.upstream), total)
	if pages > 1 {
		fmt.Fprintf(&sb, "\n第 %d / %d 页", page, pages)
	}

	rows := make([][][2]string, 0, modelChoicePageSize+4)
	for i := start; i < end; i++ {
		id := list.models[i]
		rows = append(rows, [][2]string{{
			truncateButtonText(id, 48),
			fmt.Sprintf("a:md:np:%s:%d", token, i),
		}})
	}
	if pages > 1 {
		nav := make([][2]string, 0, 3)
		if page > 1 {
			nav = append(nav, [2]string{"◀️", fmt.Sprintf("a:md:npg:%s:%d", token, page-1)})
		}
		nav = append(nav, [2]string{fmt.Sprintf("%d/%d", page, pages), "a:noop"})
		if page < pages {
			nav = append(nav, [2]string{"▶️", fmt.Sprintf("a:md:npg:%s:%d", token, page+1)})
		}
		rows = append(rows, nav)
	}
	rows = append(rows,
		[][2]string{{"🔄 重新获取", fmt.Sprintf("a:md:newu:%d", list.upstreamID)}},
		[][2]string{{"◀️ 返回", "a:md"}},
	)
	b.EditOrSend(chatID, msgID, sb.String(), tg.InlineKB(rows...))
}

// truncateButtonText 截断按钮文本但不影响 callback_data 里的下标。
func truncateButtonText(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// selectModelChoice 处理点选列表里的某个模型：校验后进入价格输入流程。
func selectModelChoice(b *core.Bot, q *tg.CallbackQuery, token, idxStr string) {
	list, ok := loadModelChoices(token)
	if !ok {
		b.AnswerCallback(q.ID, "列表已过期，请重新选择上游")
		showModelChoices(b, q.Message.Chat.ID, q.Message.MessageID, token, 1)
		return
	}
	idx, err := strconv.Atoi(idxStr)
	if err != nil || idx < 0 || idx >= len(list.models) {
		b.AnswerCallback(q.ID, "无效的模型选项")
		return
	}
	modelID := list.models[idx]
	full, err := core.NewModelName(b.Cache.Snap(), list.upstream, modelID)
	if err != nil {
		b.AnswerCallback(q.ID, opText(err, "无法选择该模型"))
		return
	}
	chatID, msgID := q.Message.Chat.ID, q.Message.MessageID
	b.AnswerCallback(q.ID, "已选择")
	b.Edit(chatID, msgID,
		"✅ 已选择模型 <code>"+html.EscapeString(full)+"</code>\n\n"+
			"请在下方消息里输入<b>输入价</b>。",
		tg.InlineKB([][2]string{{"◀️ 返回列表", "a:md"}}))
	b.AskInput(chatID, q.From.ID, "md_new_pp", full,
		"模型全名：<code>"+html.EscapeString(full)+"</code>\n\n"+
			"请输入<b>输入价</b>（$ / 1M tokens，非负数，例如 0.15）：")
}
