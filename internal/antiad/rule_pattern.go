package antiad

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

const ruleWildcardLimit = 60

var ruleAdSignal = regexp.MustCompile(`(?i)(?:from\s*)?@\w{4,}|(?:(?:https?)?://|t\.me/)[\w./?=+%&-]*|` +
	`加(?:微信|好友|群|我)|私聊|私信|入群|返利|返佣|佣金|送彩金|日赚|月入|邀请码`)

func ruleBranchCheck(pattern string) (observe func(string), risk func() string) {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return func(string) {}, func() string { return "正则语法错误：" + err.Error() }
	}
	var pending []*regexp.Regexp
	// 只固定从根到当前分支的路径，相邻分组保留完整选择，不展开组合。
	var collect func(*syntax.Regexp) string
	collect = func(node *syntax.Regexp) string {
		original := *node
		defer func() { *node = original }()
		switch original.Op {
		case syntax.OpAlternate:
			for _, branch := range original.Sub {
				if len(pending) >= 16 {
					return "规则分支超过 16 个，请收窄规则"
				}
				*node = *branch
				re, err := regexp.Compile(tree.String())
				if err != nil {
					return "无法核实正则分支：" + err.Error()
				}
				pending = append(pending, re)
				if reason := collect(node); reason != "" {
					return reason
				}
			}
			return ""
		case syntax.OpQuest:
			node.Op, node.Min, node.Max = syntax.OpRepeat, 1, 1
		case syntax.OpStar:
			node.Op = syntax.OpPlus
		case syntax.OpRepeat:
			node.Min = max(1, node.Min)
		}
		for _, sub := range node.Sub {
			if reason := collect(sub); reason != "" {
				return reason
			}
		}
		return ""
	}
	if reason := collect(tree); reason != "" {
		return func(string) {}, func() string { return reason }
	}
	observe = func(text string) {
		pending = slices.DeleteFunc(pending, func(re *regexp.Regexp) bool { return re.MatchString(text) })
	}
	risk = func() string {
		if len(pending) > 0 {
			return "存在未命中任何广告样本的分支：" + pending[0].String()
		}
		return ""
	}
	return observe, risk
}

func exactRulePattern(text string) string {
	return `\A` + regexp.QuoteMeta(text) + `\z`
}

func exactRuleTexts(pattern string) []string {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil
	}
	branches := []*syntax.Regexp{tree}
	if tree.Op == syntax.OpAlternate {
		branches = tree.Sub
	}
	texts := make([]string, 0, len(branches))
	for _, branch := range branches {
		parts := branch.Sub
		if branch.Op != syntax.OpConcat || len(parts) != 3 ||
			parts[0].Op != syntax.OpBeginText || parts[1].Op != syntax.OpLiteral || parts[2].Op != syntax.OpEndText ||
			parts[1].Flags&(syntax.FoldCase|syntax.OneLine) != syntax.OneLine {
			return nil
		}
		texts = append(texts, string(parts[1].Rune))
	}
	return texts
}

func rulePatternRisk(pattern string) string {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "正则语法错误：" + err.Error()
	}
	shape := inspectRulePattern(tree)
	if shape.wildcards > ruleWildcardLimit {
		return "通配范围过宽，请限定间隔，每个分支的通配总长度不能超过 60 个字符"
	}
	if !shape.signal || shape.context < 4 {
		return "规则过宽：每个分支必须同时包含至少 4 个固定上下文字和不可省略的招揽、联系方式、链接或返利等广告特征"
	}
	return ""
}

type rulePatternShape struct {
	context   int
	signal    bool
	link      bool
	wildcards int
}

// 各分支取最少的必选上下文、共同具备的载荷和最大的通配量，无需展开组合。
func inspectRulePattern(node *syntax.Regexp) (shape rulePatternShape) {
	switch node.Op {
	case syntax.OpLiteral:
		text := strings.ToLower(string(node.Rune))
		context := ruleAdSignal.ReplaceAllString(text, "")
		shape.signal = context != text || strings.Contains(text, "刷单日结")
		shape.link = strings.Contains(text, "://") || strings.Contains(text, "t.me/")
		switch strings.TrimSpace(context) {
		case "from", "http", "https":
			return shape
		}
		for _, char := range context {
			if unicode.IsLetter(char) {
				shape.context++
			}
		}
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		shape.wildcards = 1
	case syntax.OpCharClass:
		var size rune
		for index := 0; index < len(node.Rune); index += 2 {
			size += node.Rune[index+1] - node.Rune[index] + 1
		}
		if size > 64 {
			shape.wildcards = 1
		}
	case syntax.OpCapture, syntax.OpQuest, syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		shape = inspectRulePattern(node.Sub[0])
		if node.Op == syntax.OpQuest || node.Op == syntax.OpStar || node.Op == syntax.OpRepeat && node.Min == 0 {
			shape.context, shape.signal = 0, false
		}
		if node.Op == syntax.OpRepeat && node.Max >= 0 {
			shape.wildcards = min(ruleWildcardLimit+1, shape.wildcards*node.Max)
		} else if shape.wildcards > 0 && (node.Op == syntax.OpStar || node.Op == syntax.OpPlus || node.Max < 0) {
			shape.wildcards = ruleWildcardLimit + 1
		}
	case syntax.OpConcat, syntax.OpAlternate:
		for index, sub := range node.Sub {
			part := inspectRulePattern(sub)
			if node.Op == syntax.OpAlternate && index > 0 {
				shape.context = min(shape.context, part.context)
				shape.signal = shape.signal && part.signal
				shape.wildcards = max(shape.wildcards, part.wildcards)
			} else {
				// 链接后的捕获组可能只是域名或路径，不能算作独立上下文。
				if !shape.link {
					shape.context += part.context
				}
				shape.signal = shape.signal || part.signal
				shape.wildcards += part.wildcards
			}
			shape.link = shape.link || part.link
		}
	}
	return shape
}
