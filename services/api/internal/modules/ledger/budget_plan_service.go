package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const maxPlanBatchItems = 1200

type BudgetPlanReference struct {
	RecentMonths            int    `json:"recentMonths"`
	AvgIncomeMinor          int64  `json:"avgIncomeMinor"`
	AvgNetExpenseMinor      int64  `json:"avgNetExpenseMinor"`
	SameMonthLastYear       string `json:"sameMonthLastYear,omitempty"`
	LastYearIncomeMinor     *int64 `json:"lastYearIncomeMinor,omitempty"`
	LastYearNetExpenseMinor *int64 `json:"lastYearNetExpenseMinor,omitempty"`
}

type BudgetPlanCategory struct {
	CategoryID            string `json:"categoryId"`
	Name                  string `json:"name"`
	Archived              bool   `json:"archived"`
	PlannedMinor          *int64 `json:"plannedMinor"`
	LastMonthPlannedMinor *int64 `json:"lastMonthPlannedMinor"`
	LastMonthActualMinor  *int64 `json:"lastMonthActualMinor"`
}

type BudgetPlan struct {
	Book              Book                 `json:"book"`
	Month             string               `json:"month"`
	CanEdit           bool                 `json:"canEdit"`
	MaxPlanMonth      string               `json:"maxPlanMonth"`
	PlannedTotalMinor int64                `json:"plannedTotalMinor"`
	Reference         BudgetPlanReference  `json:"reference"`
	Categories        []BudgetPlanCategory `json:"categories"`
}

type BudgetYearPlanMonth struct {
	Month             string `json:"month"`
	CanEdit           bool   `json:"canEdit"`
	PlannedTotalMinor int64  `json:"plannedTotalMinor"`
}

type BudgetYearPlanCategory struct {
	CategoryID          string   `json:"categoryId"`
	Name                string   `json:"name"`
	Archived            bool     `json:"archived"`
	AnnualPlannedMinor  int64    `json:"annualPlannedMinor"`
	MonthlyPlannedMinor []*int64 `json:"monthlyPlannedMinor"`
}

type BudgetYearPlan struct {
	Book                    Book                     `json:"book"`
	Year                    int                      `json:"year"`
	MaxPlanMonth            string                   `json:"maxPlanMonth"`
	Months                  []BudgetYearPlanMonth    `json:"months"`
	AnnualPlannedTotalMinor int64                    `json:"annualPlannedTotalMinor"`
	Reference               BudgetPlanReference      `json:"reference"`
	Categories              []BudgetYearPlanCategory `json:"categories"`
}

type BudgetPlanItemInput struct {
	Month       string `json:"month"`
	CategoryID  string `json:"categoryId"`
	AmountMinor *int64 `json:"amountMinor"`
}

type BudgetPlanUpsertInput struct {
	Items []BudgetPlanItemInput `json:"items"`
}

type BudgetPlanUpsertResult struct {
	UpdatedCount int `json:"updatedCount"`
	ClearedCount int `json:"clearedCount"`
}

type BudgetPlanTemplateEntry struct {
	CategoryID  string `json:"categoryId"`
	AmountMinor *int64 `json:"amountMinor"`
}

type BudgetPlanCopyInput struct {
	Mode            string                    `json:"mode"`
	SourceMonth     string                    `json:"sourceMonth"`
	SourceType      string                    `json:"sourceType"`
	TargetMonth     string                    `json:"targetMonth"`
	TargetYear      int                       `json:"targetYear"`
	OnlyEmptyMonths bool                      `json:"onlyEmptyMonths"`
	Entries         []BudgetPlanTemplateEntry `json:"entries"`
}

type BudgetPlanCopyResult struct {
	AffectedMonths []string `json:"affectedMonths"`
	UpdatedCount   int      `json:"updatedCount"`
	ClearedCount   int      `json:"clearedCount"`
}

type BudgetPlanApplyInput struct {
	OperationID string   `json:"operationId"`
	Month       string   `json:"month"`
	Mode        string   `json:"mode"`
	CategoryIDs []string `json:"categoryIds"`
}

type BudgetPlanApplyResult struct {
	Month               string           `json:"month"`
	Mode                string           `json:"mode"`
	AppliedCount        int              `json:"appliedCount"`
	TotalAllocatedMinor int64            `json:"totalAllocatedMinor"`
	Movements           []BudgetMovement `json:"movements"`
}

func attachBudgetPlans(ctx context.Context, tx pgx.Tx, bookID string, result *Budget) error {
	plans, err := budgetPlansForMonth(ctx, tx, bookID, result.Month)
	if err != nil {
		return err
	}
	var total int64
	hasPlan := false
	present := make(map[string]bool, len(result.Categories))
	for i := range result.Categories {
		catID := result.Categories[i].CategoryID
		present[catID] = true
		if amt, ok := plans[catID]; ok {
			v := amt
			result.Categories[i].PlannedMinor = &v
			total += amt
			hasPlan = true
		}
	}
	// 保留历史月中曾设过计划但无流水/结转的已归档分类
	if len(plans) > 0 {
		var missingIDs bool
		for catID := range plans {
			if !present[catID] {
				missingIDs = true
				break
			}
		}
		if missingIDs {
			cats, err := categoriesForBook(ctx, tx, bookID, "expense", true)
			if err != nil {
				return err
			}
			for _, c := range cats {
				if present[c.ID] {
					continue
				}
				if amt, ok := plans[c.ID]; ok {
					v := amt
					result.Categories = append(result.Categories, BudgetCategory{
						CategoryID:   c.ID,
						Name:         c.Name,
						Archived:     c.Archived,
						PlannedMinor: &v,
					})
					total += amt
					hasPlan = true
				}
			}
		}
	}
	result.HasPlan = hasPlan
	result.PlannedTotalMinor = total
	return nil
}

func loadPlanReference(ctx context.Context, tx pgx.Tx, bookID string, book Book, sameMonthLastYear string) (BudgetPlanReference, error) {
	ref := BudgetPlanReference{RecentMonths: 3}
	lastCompleted := addBudgetMonths(book.CurrentMonth, -1)
	firstRecent := addBudgetMonths(lastCompleted, -2)
	recentSums, err := reportMonthSums(ctx, tx, bookID, firstRecent, lastCompleted, cny)
	if err != nil {
		return ref, err
	}
	var incSum, expSum int64
	var activeMonths int64
	for offset := 0; offset < 3; offset++ {
		m := addBudgetMonths(firstRecent, offset)
		if s, ok := recentSums[m]; ok {
			summary := s.summary()
			incSum += summary.IncomeMinor
			expSum += summary.NetExpenseMinor
			activeMonths++
		}
	}
	if activeMonths > 0 {
		ref.AvgIncomeMinor = incSum / activeMonths
		ref.AvgNetExpenseMinor = expSum / activeMonths
	}
	if sameMonthLastYear != "" && sameMonthLastYear <= book.CurrentMonth {
		ref.SameMonthLastYear = sameMonthLastYear
		lySums, err := reportMonthSums(ctx, tx, bookID, sameMonthLastYear, sameMonthLastYear, cny)
		if err != nil {
			return ref, err
		}
		if s, ok := lySums[sameMonthLastYear]; ok {
			summary := s.summary()
			inc, exp := summary.IncomeMinor, summary.NetExpenseMinor
			ref.LastYearIncomeMinor = &inc
			ref.LastYearNetExpenseMinor = &exp
		}
	}
	return ref, nil
}

func (s *Service) BudgetPlan(ctx context.Context, userID, month string) (BudgetPlan, error) {
	book := s.book()
	if month == "" {
		month = nextBudgetMonth(book.CurrentMonth)
	}
	if !validPlanViewMonth(month, book.CurrentMonth) {
		return BudgetPlan{}, validation("计划月份无效或超出未来 5 年范围")
	}
	canEdit, _ := classifyPlanEditMonth(month, book.CurrentMonth)
	result := BudgetPlan{
		Book:         book,
		Month:        month,
		CanEdit:      canEdit,
		MaxPlanMonth: maxBudgetPlanMonth(book.CurrentMonth),
		Reference:    BudgetPlanReference{RecentMonths: 3},
		Categories:   make([]BudgetPlanCategory, 0),
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (BudgetPlan, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return result, nil
		}
		if err != nil {
			return BudgetPlan{}, err
		}
		result.Book.Initialized = true
		cats, err := categoriesForBook(ctx, tx, bookID, "expense", true)
		if err != nil {
			return BudgetPlan{}, err
		}
		plans, err := budgetPlansForMonth(ctx, tx, bookID, month)
		if err != nil {
			return BudgetPlan{}, err
		}
		prevMonth := addBudgetMonths(month, -1)
		prevPlans, err := budgetPlansForMonth(ctx, tx, bookID, prevMonth)
		if err != nil {
			return BudgetPlan{}, err
		}
		var prevActual map[string]int64
		if prevMonth <= book.CurrentMonth {
			prevBudget, err := budgetMonth(book, prevMonth)
			if err != nil {
				return BudgetPlan{}, err
			}
			prevSnap, err := readBudget(ctx, tx, bookID, prevBudget)
			if err != nil {
				return BudgetPlan{}, err
			}
			prevActual = make(map[string]int64, len(prevSnap.Categories))
			for _, c := range prevSnap.Categories {
				prevActual[c.CategoryID] = c.NetUsedMinor
			}
		}
		sameLastYear := addBudgetMonths(month, -12)
		result.Reference, err = loadPlanReference(ctx, tx, bookID, book, sameLastYear)
		if err != nil {
			return BudgetPlan{}, err
		}
		isFuture := month > book.CurrentMonth
		for _, c := range cats {
			planned, hasPlanned := plans[c.ID]
			if c.Archived && (isFuture || !hasPlanned) {
				continue
			}
			row := BudgetPlanCategory{
				CategoryID: c.ID,
				Name:       c.Name,
				Archived:   c.Archived,
			}
			if hasPlanned {
				v := planned
				row.PlannedMinor = &v
				result.PlannedTotalMinor += planned
			}
			if lp, ok := prevPlans[c.ID]; ok {
				v := lp
				row.LastMonthPlannedMinor = &v
			}
			if prevActual != nil {
				v := prevActual[c.ID]
				row.LastMonthActualMinor = &v
			}
			result.Categories = append(result.Categories, row)
		}
		return result, nil
	})
}

func (s *Service) BudgetYearPlan(ctx context.Context, userID string, year int) (BudgetYearPlan, error) {
	book := s.book()
	if year == 0 {
		t, _ := parseBudgetMonthTime(book.CurrentMonth)
		year = t.Year()
	}
	if !validPlanYear(year, book.CurrentMonth) {
		return BudgetYearPlan{}, validation("计划年份无效或超出未来 5 年范围")
	}
	months := yearMonthStrings(year)
	monthSummaries := make([]BudgetYearPlanMonth, 12)
	for i, m := range months {
		canEdit, _ := classifyPlanEditMonth(m, book.CurrentMonth)
		monthSummaries[i] = BudgetYearPlanMonth{Month: m, CanEdit: canEdit}
	}
	result := BudgetYearPlan{
		Book:         book,
		Year:         year,
		MaxPlanMonth: maxBudgetPlanMonth(book.CurrentMonth),
		Months:       monthSummaries,
		Reference:    BudgetPlanReference{RecentMonths: 3},
		Categories:   make([]BudgetYearPlanCategory, 0),
	}
	return ledgerTx(ctx, s, true, func(tx pgx.Tx) (BudgetYearPlan, error) {
		bookID, err := findBook(ctx, tx, userID)
		if errors.Is(err, ErrNotFound) {
			return result, nil
		}
		if err != nil {
			return BudgetYearPlan{}, err
		}
		result.Book.Initialized = true
		cats, err := categoriesForBook(ctx, tx, bookID, "expense", true)
		if err != nil {
			return BudgetYearPlan{}, err
		}
		byMonth, err := budgetPlansForRange(ctx, tx, bookID, months[0], months[11])
		if err != nil {
			return BudgetYearPlan{}, err
		}
		result.Reference, err = loadPlanReference(ctx, tx, bookID, book, "")
		if err != nil {
			return BudgetYearPlan{}, err
		}
		for _, c := range cats {
			monthly := make([]*int64, 12)
			var rowTotal int64
			hasAny := false
			for i, m := range months {
				if amt, ok := byMonth[m][c.ID]; ok {
					v := amt
					monthly[i] = &v
					rowTotal += amt
					result.Months[i].PlannedTotalMinor += amt
					result.AnnualPlannedTotalMinor += amt
					hasAny = true
				}
			}
			if c.Archived && !hasAny {
				continue
			}
			result.Categories = append(result.Categories, BudgetYearPlanCategory{
				CategoryID:          c.ID,
				Name:                c.Name,
				Archived:            c.Archived,
				AnnualPlannedMinor:  rowTotal,
				MonthlyPlannedMinor: monthly,
			})
		}
		return result, nil
	})
}

func (s *Service) UpsertBudgetPlans(ctx context.Context, userID string, in BudgetPlanUpsertInput) (BudgetPlanUpsertResult, error) {
	if len(in.Items) == 0 || len(in.Items) > maxPlanBatchItems {
		return BudgetPlanUpsertResult{}, validation("每次须提交 1 至 1200 条预算计划")
	}
	book := s.book()
	type itemKey struct{ month, catID string }
	seen := make(map[itemKey]bool, len(in.Items))
	normalized := make([]BudgetPlanItemInput, 0, len(in.Items))
	for _, item := range in.Items {
		canEdit, locked := classifyPlanEditMonth(item.Month, book.CurrentMonth)
		if locked {
			return BudgetPlanUpsertResult{}, conflict("ledger_budget_plan_locked", "历史月份的预算计划已锁定，不可修改")
		}
		if !canEdit {
			return BudgetPlanUpsertResult{}, validation("计划月份无效或超出未来 5 年范围")
		}
		catID, err := canonicalID(item.CategoryID)
		if err != nil {
			return BudgetPlanUpsertResult{}, err
		}
		if item.AmountMinor != nil && (*item.AmountMinor < 0 || *item.AmountMinor > maxMinor) {
			return BudgetPlanUpsertResult{}, validation("计划金额须为 0 或正数且在支持范围内")
		}
		k := itemKey{item.Month, catID}
		if seen[k] {
			return BudgetPlanUpsertResult{}, validation("请求中包含重复的月份与分类")
		}
		seen[k] = true
		normalized = append(normalized, BudgetPlanItemInput{
			Month:       item.Month,
			CategoryID:  catID,
			AmountMinor: item.AmountMinor,
		})
	}
	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (BudgetPlanUpsertResult, error) {
		catCache := make(map[string]Category)
		var out BudgetPlanUpsertResult
		for _, item := range normalized {
			c, ok := catCache[item.CategoryID]
			if !ok {
				var err error
				c, err = findCategory(ctx, tx, bookID, item.CategoryID)
				if err != nil {
					return BudgetPlanUpsertResult{}, err
				}
				if c.Kind != "expense" {
					return BudgetPlanUpsertResult{}, validation("预算计划仅支持支出分类")
				}
				catCache[item.CategoryID] = c
			}
			if item.AmountMinor == nil {
				deleted, err := deleteBudgetPlan(ctx, tx, bookID, item.Month, item.CategoryID)
				if err != nil {
					return BudgetPlanUpsertResult{}, err
				}
				if deleted {
					out.ClearedCount++
				}
				continue
			}
			if c.Archived {
				return BudgetPlanUpsertResult{}, conflict("ledger_budget_conflict", "已归档分类不能设置预算计划")
			}
			if err := upsertBudgetPlan(ctx, tx, budgetPlanWrite{
				ID: uuid.NewString(), BookID: bookID, Month: item.Month, CategoryID: item.CategoryID, AmountMinor: *item.AmountMinor,
			}); err != nil {
				return BudgetPlanUpsertResult{}, err
			}
			out.UpdatedCount++
		}
		return out, nil
	})
}

func (s *Service) CopyBudgetPlans(ctx context.Context, userID string, in BudgetPlanCopyInput) (BudgetPlanCopyResult, error) {
	book := s.book()
	switch in.Mode {
	case "from_month":
		if in.SourceType != "plan" && in.SourceType != "actual_expense" {
			return BudgetPlanCopyResult{}, validation("复制来源类型无效")
		}
		if !validPlanViewMonth(in.SourceMonth, book.CurrentMonth) {
			return BudgetPlanCopyResult{}, validation("来源月份无效")
		}
		if in.SourceType == "actual_expense" && in.SourceMonth > book.CurrentMonth {
			return BudgetPlanCopyResult{}, validation("实际支出复制仅支持当前月及历史月")
		}
		canEdit, locked := classifyPlanEditMonth(in.TargetMonth, book.CurrentMonth)
		if locked {
			return BudgetPlanCopyResult{}, conflict("ledger_budget_plan_locked", "历史月份的预算计划已锁定，不可修改")
		}
		if !canEdit {
			return BudgetPlanCopyResult{}, validation("目标月份无效或超出未来 5 年范围")
		}
		if in.TargetMonth == in.SourceMonth {
			return BudgetPlanCopyResult{}, validation("目标月份不能与来源月份相同")
		}
		return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (BudgetPlanCopyResult, error) {
			cats, err := categoriesForBook(ctx, tx, bookID, "expense", false)
			if err != nil {
				return BudgetPlanCopyResult{}, err
			}
			active := make(map[string]bool, len(cats))
			for _, c := range cats {
				active[c.ID] = true
			}
			sourceValues := make(map[string]int64)
			if in.SourceType == "plan" {
				plans, err := budgetPlansForMonth(ctx, tx, bookID, in.SourceMonth)
				if err != nil {
					return BudgetPlanCopyResult{}, err
				}
				for catID, amt := range plans {
					if active[catID] {
						sourceValues[catID] = amt
					}
				}
			} else {
				srcBudget, err := budgetMonth(book, in.SourceMonth)
				if err != nil {
					return BudgetPlanCopyResult{}, err
				}
				snap, err := readBudget(ctx, tx, bookID, srcBudget)
				if err != nil {
					return BudgetPlanCopyResult{}, err
				}
				for _, c := range snap.Categories {
					if active[c.CategoryID] && c.NetUsedMinor > 0 {
						sourceValues[c.CategoryID] = c.NetUsedMinor
					}
				}
			}
			cleared, err := clearBudgetPlansForMonth(ctx, tx, bookID, in.TargetMonth)
			if err != nil {
				return BudgetPlanCopyResult{}, err
			}
			updated := 0
			for catID, amt := range sourceValues {
				if err := upsertBudgetPlan(ctx, tx, budgetPlanWrite{
					ID: uuid.NewString(), BookID: bookID, Month: in.TargetMonth, CategoryID: catID, AmountMinor: amt,
				}); err != nil {
					return BudgetPlanCopyResult{}, err
				}
				updated++
			}
			return BudgetPlanCopyResult{
				AffectedMonths: []string{in.TargetMonth},
				UpdatedCount:   updated,
				ClearedCount:   cleared,
			}, nil
		})

	case "apply_template":
		if !validPlanYear(in.TargetYear, book.CurrentMonth) {
			return BudgetPlanCopyResult{}, validation("目标年份无效或超出未来 5 年范围")
		}
		if len(in.Entries) == 0 || len(in.Entries) > 200 {
			return BudgetPlanCopyResult{}, validation("模板条目须介于 1 和 200 之间")
		}
		seen := make(map[string]bool, len(in.Entries))
		entries := make([]BudgetPlanTemplateEntry, 0, len(in.Entries))
		for _, e := range in.Entries {
			catID, err := canonicalID(e.CategoryID)
			if err != nil {
				return BudgetPlanCopyResult{}, err
			}
			if seen[catID] {
				return BudgetPlanCopyResult{}, validation("模板中包含重复的分类")
			}
			seen[catID] = true
			if e.AmountMinor != nil && (*e.AmountMinor < 0 || *e.AmountMinor > maxMinor) {
				return BudgetPlanCopyResult{}, validation("模板金额须为 0 或正数且在支持范围内")
			}
			entries = append(entries, BudgetPlanTemplateEntry{CategoryID: catID, AmountMinor: e.AmountMinor})
		}
		allMonths := yearMonthStrings(in.TargetYear)
		var editableMonths []string
		for _, m := range allMonths {
			if ok, _ := classifyPlanEditMonth(m, book.CurrentMonth); ok {
				editableMonths = append(editableMonths, m)
			}
		}
		if len(editableMonths) == 0 {
			return BudgetPlanCopyResult{}, conflict("ledger_budget_plan_locked", "目标年份没有可编辑的月份")
		}
		return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (BudgetPlanCopyResult, error) {
			for _, e := range entries {
				c, err := findCategory(ctx, tx, bookID, e.CategoryID)
				if err != nil {
					return BudgetPlanCopyResult{}, err
				}
				if c.Kind != "expense" {
					return BudgetPlanCopyResult{}, validation("预算计划仅支持支出分类")
				}
				if e.AmountMinor != nil && c.Archived {
					return BudgetPlanCopyResult{}, conflict("ledger_budget_conflict", "已归档分类不能设置预算计划")
				}
			}
			existingByMonth := make(map[string]map[string]int64)
			if in.OnlyEmptyMonths {
				var err error
				existingByMonth, err = budgetPlansForRange(ctx, tx, bookID, editableMonths[0], editableMonths[len(editableMonths)-1])
				if err != nil {
					return BudgetPlanCopyResult{}, err
				}
			}
			var affected []string
			var updated, cleared int
			for _, m := range editableMonths {
				if in.OnlyEmptyMonths && len(existingByMonth[m]) > 0 {
					continue
				}
				affected = append(affected, m)
				for _, e := range entries {
					if e.AmountMinor == nil {
						del, err := deleteBudgetPlan(ctx, tx, bookID, m, e.CategoryID)
						if err != nil {
							return BudgetPlanCopyResult{}, err
						}
						if del {
							cleared++
						}
						continue
					}
					if err := upsertBudgetPlan(ctx, tx, budgetPlanWrite{
						ID: uuid.NewString(), BookID: bookID, Month: m, CategoryID: e.CategoryID, AmountMinor: *e.AmountMinor,
					}); err != nil {
						return BudgetPlanCopyResult{}, err
					}
					updated++
				}
			}
			if affected == nil {
				affected = make([]string, 0)
			}
			return BudgetPlanCopyResult{
				AffectedMonths: affected,
				UpdatedCount:   updated,
				ClearedCount:   cleared,
			}, nil
		})
	default:
		return BudgetPlanCopyResult{}, validation("复制模式无效")
	}
}

func formatCNYMinor(minor int64) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	yuan := minor / 100
	fen := minor % 100
	if neg {
		return fmt.Sprintf("-¥%d.%02d", yuan, fen)
	}
	return fmt.Sprintf("¥%d.%02d", yuan, fen)
}

func (s *Service) ApplyBudgetPlan(ctx context.Context, userID string, in BudgetPlanApplyInput) (BudgetPlanApplyResult, error) {
	operationID, err := canonicalID(in.OperationID)
	if err != nil {
		return BudgetPlanApplyResult{}, err
	}
	if in.Mode == "" {
		in.Mode = "top_up"
	}
	if in.Mode != "top_up" && in.Mode != "full_plan" {
		return BudgetPlanApplyResult{}, validation("一键拨款模式无效")
	}
	book := s.book()
	if !validDay(in.Month + "-01") {
		return BudgetPlanApplyResult{}, validation("月份无效")
	}
	if in.Month != book.CurrentMonth {
		return BudgetPlanApplyResult{}, conflict("ledger_budget_conflict", "只能对当前月按计划拨款")
	}
	filterIDs := make([]string, 0, len(in.CategoryIDs))
	for _, raw := range in.CategoryIDs {
		id, err := canonicalID(raw)
		if err != nil {
			return BudgetPlanApplyResult{}, err
		}
		filterIDs = append(filterIDs, id)
	}
	slices.Sort(filterIDs)
	filterIDs = slices.Compact(filterIDs)

	requestDigest := struct {
		Action      string   `json:"action"`
		Month       string   `json:"month"`
		Mode        string   `json:"mode"`
		CategoryIDs []string `json:"categoryIds"`
	}{Action: "apply_budget_plan", Month: in.Month, Mode: in.Mode, CategoryIDs: filterIDs}

	return writeBook(ctx, s, userID, func(tx pgx.Tx, bookID string) (BudgetPlanApplyResult, error) {
		return runBookOperation(ctx, tx, bookID, operationID, requestDigest, func() (BudgetPlanApplyResult, error) {
			monthBudget, err := budgetMonth(book, "")
			if err != nil {
				return BudgetPlanApplyResult{}, err
			}
			h, err := loadBudgetHistory(ctx, tx, bookID, monthBudget)
			if err != nil {
				return BudgetPlanApplyResult{}, err
			}
			current, _, err := h.calculate(monthBudget, "")
			if err != nil {
				return BudgetPlanApplyResult{}, err
			}
			if err := attachBudgetPlans(ctx, tx, bookID, &current); err != nil {
				return BudgetPlanApplyResult{}, err
			}
			allocs, totalIncrease, shortfall := computeApplyPlanAllocations(current, in.Mode, filterIDs)
			if shortfall > 0 {
				return BudgetPlanApplyResult{}, conflict(
					"ledger_budget_insufficient_funds",
					fmt.Sprintf("待分配资金不足：本次按计划拨款需要 %s，当前待分配 %s，还差 %s",
						formatCNYMinor(totalIncrease), formatCNYMinor(max(0, current.UnassignedMinor)), formatCNYMinor(shortfall)),
				)
			}
			result := BudgetPlanApplyResult{
				Month:     in.Month,
				Mode:      in.Mode,
				Movements: make([]BudgetMovement, 0, len(allocs)),
			}
			for _, a := range allocs {
				catID := a.CategoryID
				mvIn := BudgetMovementInput{
					Month:        in.Month,
					Kind:         "allocate",
					AmountMinor:  a.AmountMinor,
					ToCategoryID: &catID,
				}
				h.movements = append(h.movements, BudgetMovement{BudgetMovementInput: mvIn})
				if _, _, err := h.calculate(monthBudget, ""); err != nil {
					return BudgetPlanApplyResult{}, err
				}
				body, err := json.Marshal(mvIn)
				if err != nil {
					return BudgetPlanApplyResult{}, ledgerError("生成预算请求摘要", err)
				}
				hash := sha256.Sum256(body)
				inserted, err := insertBudgetMovement(ctx, tx, bookID, uuid.NewString(), uuid.NewString(), hash[:], mvIn)
				if err != nil {
					return BudgetPlanApplyResult{}, err
				}
				result.Movements = append(result.Movements, inserted)
				result.TotalAllocatedMinor += a.AmountMinor
			}
			result.AppliedCount = len(result.Movements)
			return result, nil
		})
	})
}
