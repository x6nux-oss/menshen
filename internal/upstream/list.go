package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// 从上游获取可用模型 ID 列表。新增模型只允许从这个列表里选，
// 避免手输模型 ID 拼错或与上游实际模型不一致（判定时表现为 404 放行）。

const (
	// 单页与总页数上限：模型列表只用于管理员选型，避免异常上游把
	// 响应无限放大（或死循环分页）。
	listModelsPerPage = 500
	listModelsMaxPage = 10
	// 响应体上限：正常模型列表远小于此，超出说明上游返回了异常内容。
	listModelsMaxBytes = 8 << 20
)

// ListModels 按渠道类型向上游查询可用模型 ID。
//
// 返回的 ID 已去掉 Gemini 的 "models/" 前缀，去空、去重并排序。
func ListModels(ctx context.Context, client *http.Client, u *Upstream) ([]string, error) {
	if u == nil {
		return nil, fmt.Errorf("上游不存在")
	}
	if client == nil {
		client = http.DefaultClient
	}
	var (
		ids []string
		err error
	)
	switch u.EffectiveKind() {
	case KindAnthropic:
		ids, err = listAnthropicModels(ctx, client, u)
	case KindGemini:
		ids, err = listGeminiModels(ctx, client, u)
	case KindCloudflare:
		ids, err = listCloudflareModels(ctx, client, u)
	default:
		ids, err = listOpenAIModels(ctx, client, u)
	}
	if err != nil {
		return nil, err
	}
	return cleanModelIDs(ids), nil
}

func listOpenAIModels(ctx context.Context, client *http.Client, u *Upstream) ([]string, error) {
	base := strings.TrimRight(u.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("上游 %s 未配置 base_url", u.Name)
	}
	raw, err := getModelsJSON(ctx, client, u, base+"/v1/models")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("上游 %s 模型列表解析失败: %w", u.Name, err)
	}
	ids := make([]string, 0, len(resp.Data)+len(resp.Models))
	for _, m := range resp.Data {
		ids = append(ids, m.ID)
	}
	for _, m := range resp.Models {
		ids = append(ids, m.ID)
	}
	if len(ids) == 0 {
		// 有些兼容网关直接返回 {"models":["a","b"]} 或 JSON 数组。
		var names []string
		if json.Unmarshal(raw, &names) == nil {
			ids = names
		} else {
			var env struct {
				Models []string `json:"models"`
			}
			if json.Unmarshal(raw, &env) == nil {
				ids = env.Models
			}
		}
	}
	return ids, nil
}

func listAnthropicModels(ctx context.Context, client *http.Client, u *Upstream) ([]string, error) {
	base := strings.TrimRight(u.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("上游 %s 未配置 base_url", u.Name)
	}
	var ids []string
	after := ""
	for range listModelsMaxPage {
		q := url.Values{}
		q.Set("limit", fmt.Sprint(listModelsPerPage))
		if after != "" {
			q.Set("after_id", after)
		}
		raw, err := getModelsJSON(ctx, client, u, base+"/v1/models?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var resp struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("上游 %s 模型列表解析失败: %w", u.Name, err)
		}
		for _, m := range resp.Data {
			ids = append(ids, m.ID)
		}
		if !resp.HasMore || resp.LastID == "" || resp.LastID == after {
			break
		}
		after = resp.LastID
	}
	return ids, nil
}

func listGeminiModels(ctx context.Context, client *http.Client, u *Upstream) ([]string, error) {
	base := strings.TrimRight(u.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("上游 %s 未配置 base_url", u.Name)
	}
	var ids []string
	pageToken := ""
	for range listModelsMaxPage {
		q := url.Values{}
		q.Set("pageSize", fmt.Sprint(listModelsPerPage))
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		raw, err := getModelsJSON(ctx, client, u, base+"/models?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var resp struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("上游 %s 模型列表解析失败: %w", u.Name, err)
		}
		for _, m := range resp.Models {
			ids = append(ids, strings.TrimPrefix(m.Name, "models/"))
		}
		if resp.NextPageToken == "" || resp.NextPageToken == pageToken {
			break
		}
		pageToken = resp.NextPageToken
	}
	return ids, nil
}

func listCloudflareModels(ctx context.Context, client *http.Client, u *Upstream) ([]string, error) {
	base := strings.TrimRight(u.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("上游 %s 未配置 base_url", u.Name)
	}
	var ids []string
	for page := 1; page <= listModelsMaxPage; page++ {
		q := url.Values{}
		q.Set("per_page", fmt.Sprint(listModelsPerPage))
		q.Set("page", fmt.Sprint(page))
		raw, err := getModelsJSON(ctx, client, u, base+"/ai/models/search?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var resp struct {
			Result []struct {
				Name string `json:"name"`
				ID   string `json:"id"`
			} `json:"result"`
			ResultInfo struct {
				TotalPages int `json:"total_pages"`
			} `json:"result_info"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("上游 %s 模型列表解析失败: %w", u.Name, err)
		}
		for _, m := range resp.Result {
			if m.Name != "" {
				ids = append(ids, m.Name)
			} else {
				ids = append(ids, m.ID)
			}
		}
		if len(resp.Result) < listModelsPerPage ||
			(resp.ResultInfo.TotalPages > 0 && page >= resp.ResultInfo.TotalPages) {
			break
		}
	}
	return ids, nil
}

func getModelsJSON(ctx context.Context, client *http.Client, u *Upstream, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("上游 %s 模型列表请求构造失败: %w", u.Name, err)
	}
	u.SetAuth(req)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("上游 %s 模型列表请求失败: %w", u.Name, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, listModelsMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("上游 %s 模型列表读取失败: %w", u.Name, err)
	}
	if len(raw) > listModelsMaxBytes {
		return nil, fmt.Errorf("上游 %s 模型列表响应过大", u.Name)
	}
	if resp.StatusCode >= 300 {
		detail := ""
		if u.EffectiveKind() == KindCloudflare {
			detail = CFErrorMessage(raw)
		}
		if detail == "" {
			detail = truncateListError(string(raw))
		}
		return nil, fmt.Errorf("上游 %s 获取模型列表失败：HTTP %d: %s",
			u.Name, resp.StatusCode, detail)
	}
	return raw, nil
}

func truncateListError(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const max = 300
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func cleanModelIDs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
