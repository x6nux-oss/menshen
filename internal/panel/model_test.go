package panel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"menshen/internal/testutil"
	"menshen/internal/tg"
)

// TestParseModelListValidates 验证模型列表输入的校验：顺序保留、
// 去重、每个都必须存在且启用——配一个不存在的名字，判定链路会在
// 每条消息上拿 404，而表现只是判定失败后放行。
func TestParseModelListValidates(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	if _, err := b.Store.Write.Exec(`INSERT INTO models (name,prompt_price,
		completion_price,cache_read_price,cache_write_price,enabled) VALUES
		('a/m1',0,0,0,0,1),('b/m2',0,0,0,0,1)`); err != nil {
		t.Fatal(err)
	}
	if err := b.Cache.Reload(); err != nil {
		t.Fatal(err)
	}

	got, err := parseModelList(b.Cache.Snap(), " a/m1 , b/m2 ,a/m1")
	if err != nil {
		t.Fatalf("合法列表被拒: %v", err)
	}
	if !slices.Equal(got, []string{"a/m1", "b/m2"}) {
		t.Errorf("应保留顺序并去重，得到 %v", got)
	}

	if _, err := parseModelList(b.Cache.Snap(), "a/m1, nope"); err == nil {
		t.Error("不存在的模型应被拒")
	}
	if _, err := parseModelList(b.Cache.Snap(), "  "); err == nil {
		t.Error("空列表应被拒")
	}

	if _, err := b.Store.Write.Exec(
		`UPDATE models SET enabled=0 WHERE name='b/m2'`); err != nil {
		t.Fatal(err)
	}
	if err := b.Cache.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := parseModelList(b.Cache.Snap(), "b/m2"); err == nil {
		t.Error("停用的模型应被拒")
	}
}

// TestModelUpstreamPick：新增模型必须先选上游（模型名前缀的唯一来源）。
// 一个可用上游都没有时要给出明确的下一步，而不是让人对着空列表点。
func TestModelUpstreamPick(t *testing.T) {
	_, b := testutil.NewTestRegistry(t, dispatch)
	fake := b.TG.(*testutil.FakeTG)

	showModelUpstreamPick(b, 777, 0)
	text := fake.LastCall("sendMessage")["text"].(string)
	if !strings.Contains(text, "还没有可用的上游") {
		t.Errorf("没有上游时应提示先去添加:\n%s", text)
	}

	if _, err := b.Store.Write.Exec(`INSERT INTO upstreams
		(name,base_url,api_key,weight,status,supports_chat,supports_systemone)
		VALUES ('alpha','http://x','k',1,1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if err := b.Cache.Reload(); err != nil {
		t.Fatal(err)
	}
	showModelUpstreamPick(b, 777, 0)
	last := fake.LastCall("sendMessage")
	if !strings.Contains(last["text"].(string), "先选这个模型走哪个上游") {
		t.Errorf("应进入上游选择:\n%v", last["text"])
	}
	if kb := fmt.Sprint(last["reply_markup"]); !strings.Contains(kb, "a:md:newu:") {
		t.Errorf("应给出上游选择按钮，得到 %s", kb)
	}
}

// TestModelChoiceFetchAndSelect：选择上游后从上游拉取模型列表并渲染
// 可选按钮；点选只接受列表里的下标，进入价格输入流程。
func TestModelChoiceFetchAndSelect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-b"},{"id":"gpt-a"}]}`))
	}))
	defer srv.Close()

	_, b := testutil.NewTestRegistry(t, dispatch)
	fake := b.TG.(*testutil.FakeTG)
	if _, err := b.Store.Write.Exec(`INSERT INTO upstreams
		(name,base_url,api_key,weight,status,supports_chat,supports_systemone)
		VALUES ('alpha',?,'k',1,1,1,0)`, srv.URL); err != nil {
		t.Fatal(err)
	}
	if err := b.Cache.Reload(); err != nil {
		t.Fatal(err)
	}
	var upID int64
	if err := b.Store.Read.QueryRow(`SELECT id FROM upstreams WHERE name='alpha'`).Scan(&upID); err != nil {
		t.Fatal(err)
	}

	fetchAndShowModelChoices(b, 777, 0, upID, "alpha")
	if fake.LastCall("sendMessage") == nil {
		t.Fatal("应发送模型选择列表")
	}
	kb := fake.LastCall("sendMessage")["reply_markup"].(map[string]any)
	rows := kb["inline_keyboard"].([]any)
	var callback string
	for _, row := range rows {
		btn := row.([]any)[0].(map[string]any)
		if data, _ := btn["callback_data"].(string); strings.HasPrefix(data, "a:md:np:") {
			callback = data
			break
		}
	}
	if callback == "" {
		t.Fatalf("模型列表里应带选择回调: %v", rows)
	}
	parts := strings.Split(strings.TrimPrefix(callback, "a:md:np:"), ":")
	if len(parts) != 2 {
		t.Fatalf("回调格式不对: %q", callback)
	}
	token := parts[0]
	// 下标 0 对应排序后的 gpt-a；流式列表已排序，验证选择的是列表项。
	q := &tg.CallbackQuery{
		ID:      "cb",
		From:    &tg.TGUser{ID: 777},
		Message: &tg.Message{Chat: &tg.Chat{ID: 777}, MessageID: 1},
		Data:    callback,
	}
	selectModelChoice(b, q, token, "0")
	p, ok := b.TakePending(777)
	if !ok {
		t.Fatal("选择模型后应进入价格输入会话")
	}
	if p.Op != "md_new_pp" || p.Target != "alpha/gpt-a" {
		t.Errorf("pending = %+v, 期望 alpha/gpt-a 的输入价", p)
	}
	// 越界下标不得被接受
	b.DropPending(777)
	selectModelChoice(b, q, token, "99")
	if _, ok := b.TakePending(777); ok {
		t.Error("越界下标不应进入输入会话")
	}
	b.DropPending(777)
}
