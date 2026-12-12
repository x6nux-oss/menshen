package antiad

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"menshen/internal/core"
)

type reviewedRuleChange struct {
	original    RuleRow
	replacement string
	result      RuleTestResult
	reason      string
}

func applyReviewedRules(ctx context.Context, sh *core.Shared, changes []reviewedRuleChange) error {
	if len(changes) == 0 {
		return ctx.Err()
	}
	ids := make(map[int64]bool, len(changes))
	originals := make(map[string]bool, len(changes))
	for _, change := range changes {
		if ids[change.original.ID] {
			return fmt.Errorf("重复审查规则 #%d", change.original.ID)
		}
		ids[change.original.ID] = true
		originals[change.original.Pattern] = true
	}
	tx, err := sh.Store.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const guard = ` WHERE id=? AND name=? AND category=? AND note=? AND pattern=?
		AND source='ai' AND enabled=1 AND enforce=0 AND ai_managed=1`
	for _, change := range changes {
		old, pattern, test := change.original, change.replacement, change.result
		note := fmt.Sprintf("AI 审查 #%d：%s", old.ID, core.TruncateRunes(strings.TrimSpace(change.reason), 80))
		if pattern != "" {
			if _, err := CompileRulePattern(pattern); err != nil {
				return fmt.Errorf("规则 #%d 合并正则无效：%w", old.ID, err)
			}
			if test.Pattern != pattern || test.TP <= 0 || test.FP != 0 || test.Undone != 0 {
				return fmt.Errorf("规则 #%d 合并正则未通过复测", old.ID)
			}
			if originals[pattern] {
				return fmt.Errorf("规则 #%d 合并正则已存在", old.ID)
			}
			note += "；原正则：" + old.Pattern
		}
		if old.Note != "" {
			note = appendNote(note, old.Note)
		}
		note = core.TruncateRunes(note, 300)
		var result sql.Result
		if pattern == "" {
			result, err = tx.ExecContext(ctx, `UPDATE ad_rules SET source='ai_retired',enabled=0,ai_managed=0,note=?`+guard,
				note, old.ID, old.Name, old.Category, old.Note, old.Pattern)
		} else {
			result, err = tx.ExecContext(ctx, `UPDATE ad_rules SET note=?,pattern=?,last_tested_at=?,
				last_scanned=?,last_tp=?,last_fp=0,last_undone=0,last_ads_total=?,last_kinds=?`+guard+
				` AND NOT EXISTS (SELECT 1 FROM ad_rules WHERE pattern=?)`,
				note, pattern, time.Now().Unix(), test.Scanned, test.TP, test.AdsTotal, RuleKindsJSON(test.Kinds),
				old.ID, old.Name, old.Category, old.Note, old.Pattern, pattern)
		}
		if err != nil {
			return err
		}
		if rows, err := result.RowsAffected(); err != nil {
			return err
		} else if rows != 1 {
			return fmt.Errorf("规则 #%d 在审查期间已变更或合并正则已存在，整批未应用", old.ID)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := sh.Cache.Reload(); err != nil {
		return fmt.Errorf("审查结果已提交，刷新规则缓存失败：%w", err)
	}
	return nil
}
