package antiad

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestRuleBranchCheck(t *testing.T) {
	observe, risk := ruleBranchCheck(`办理贷款(?:加微信|私聊)|有问题请私聊`)
	observe("办理贷款加微信")
	observe("办理贷款私聊")
	if risk() == "" {
		t.Error("只有贷款样本，不能通过普通话题分支")
	}
	observe("有问题请私聊")
	if reason := risk(); reason != "" {
		t.Errorf("所有分支均已命中：%s", reason)
	}
	for _, pattern := range []string{`办理贷款(?:加微信|私聊)|有问题请私聊`, `办理贷款(?:加微信|私聊)?`} {
		observe, risk := ruleBranchCheck(pattern)
		observe("办理贷款加微信")
		observe("有问题请私聊")
		if risk() == "" {
			t.Errorf("不能用其他语境的私聊充当内层分支的样本：%s", pattern)
		}
		observe("办理贷款私聊")
		if reason := risk(); reason != "" {
			t.Errorf("已补齐内层分支样本：%s", reason)
		}
	}
	for _, pattern := range []string{`办理贷款加微信`, `办理贷款[甲乙]`, `办理贷款\|加微信`, `(?:甲组|乙组)(?:丙组|丁组)`} {
		observe, risk := ruleBranchCheck(pattern)
		observe("甲组丙组")
		observe("乙组丁组")
		if reason := risk(); reason != "" {
			t.Errorf("不应要求字符类或枚举所有分支组合：%s：%s", pattern, reason)
		}
	}
	observe, risk = ruleBranchCheck(strings.Repeat(`(?:甲组|乙组|丙组)`, 6))
	observe(strings.Repeat("甲组", 6))
	observe(strings.Repeat("乙组", 6))
	observe(strings.Repeat("丙组", 6))
	if reason := risk(); !strings.Contains(reason, "16") {
		t.Errorf("应限制分支数，得到 %q", reason)
	}
}

func TestExactRuleTexts(t *testing.T) {
	text := "优惠 [x].*? +1 | (abc) $^\\\n第二行"
	pattern := exactRulePattern(text)
	compiled := regexp.MustCompile(pattern)
	if !compiled.MatchString(text) || compiled.MatchString(text+"\n") || compiled.MatchString("前缀"+text) {
		t.Fatalf("未按原文精确匹配：%q", pattern)
	}
	merged := `(?:` + pattern + `)|(?:^另一个\.样本$)`
	for candidate, want := range map[string][]string{
		pattern:                          {text},
		`^另一个\.样本$`:                      {"另一个.样本"},
		merged:                           {text, "另一个.样本"},
		`(?:` + merged + `)|(?:\A第三条\z)`: {text, "另一个.样本", "第三条"},
	} {
		if got := exactRuleTexts(candidate); !slices.Equal(got, want) {
			t.Errorf("解析 %q 得到 %q，期望 %q", candidate, got, want)
		}
	}
	for _, candidate := range []string{
		``, `[`, `^$`, `普通词`, `^只有开头`, `只有结尾$`, `^a|b$`, `^a$|b`,
		`(?i)^abc$`, `\A(?i:abc)\z`, `(?m)^abc$`, `(?m)\Aabc\z`,
		`^a.c$`, `^a[bc]$`, `^a\d+$`, `^a\b$`, `^a?$`, `^a.+$`,
		merged + `|(?:\A.*\z)`, `(?:^精确$)|(?i:^abc$)`,
	} {
		if got := exactRuleTexts(candidate); got != nil {
			t.Errorf("不应认作精确全文规则：%q 得到 %q", candidate, got)
		}
	}
}

func TestRulePatternRisk(t *testing.T) {
	for _, pattern := range []string{
		`办理贷款`, `免费教程`, `免费|办理贷款加微信`, `(?:办理贷款|.)加微信`,
		`微信支付失败`, `微信版本更新`, `联系不到朋友`, `我的联系方式`, `vx 版本更新`,
		`办理贷款(?:加微信|免费)`, `办理贷款(?:加微信)?`, `加微信`, `@danfeng_chat`,
		`#US\d+DMIT`, `#US\d+DMIT(?: From @danfeng_chat)?`,
		`t\.me/\w+`, `https?://example\.com`, `@[a-z0-9_]+`,
		`t\.me/(newsroom)`, `t\.me/(newsroom|othergroup)`, `From\s+@danfeng_chat`,
		`https?://(example)\.com`, `https://example\.com`,
		`办理贷款.*加微信`, `办理贷款.+加微信`, `办理贷款.{0,999}加微信`,
		`办理贷款(?:.{0,8}){0,20}私聊`, `办理贷款(?:\s|[^\n])*私聊`,
		`办理贷款(?:\w|\s)*私聊`, `办理贷款(?:加微信|.+联系)`, `[`,
	} {
		if rulePatternRisk(pattern) == "" {
			t.Errorf("应拒绝过宽或无效的规则 %q", pattern)
		}
	}
	for _, pattern := range []string{
		`办理贷款加微信`, `办理贷款.{0,6}(加微信|私聊)`, `博彩娱乐送彩金`,
		`(?i)#US\d+DMIT.{0,40}From @danfeng_chat`, `兼职日结.{0,6}加微信`,
		`刷单日结联系`, `高薪招聘私聊`, `高薪招聘.{0,6}https?://(example)\.com`,
		`刷单日结.{0,8}联系`, `高薪招聘.{0,6}私聊`, `办理贷款.{0,6}加微信\s*vx\d+`,
		`(?:高薪招聘|兼职日结)\s*私聊`, `办理贷款加微信|博彩娱乐送彩金`,
		`注册送礼.{0,8}t\.me/\w+`, `邀请新人\s*返利`,
	} {
		if reason := rulePatternRisk(pattern); reason != "" {
			t.Errorf("误拒规则 %q：%s", pattern, reason)
		}
	}
}
