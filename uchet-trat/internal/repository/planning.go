package repository

import (
	"context"
	"fmt"
	"time"

	"uchet-trat/internal/models"
)

func (r *ExpenseRepository) Budgets(ctx context.Context, user int64, from, to string) ([]models.Budget, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id, c.name, b.limit_amount, COALESCE(SUM(e.amount), 0)
		FROM budgets b JOIN categories c ON c.id=b.category_id
		LEFT JOIN expenses e ON e.user_id=b.user_id AND e.category_id=b.category_id AND e.date BETWEEN ? AND ?
		WHERE b.user_id=? GROUP BY c.id, c.name, b.limit_amount ORDER BY c.id`, from, to, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var budgets []models.Budget
	for rows.Next() {
		var b models.Budget
		if err := rows.Scan(&b.CategoryID, &b.Category, &b.Limit, &b.Spent); err != nil {
			return nil, err
		}
		budgets = append(budgets, b)
	}
	return budgets, rows.Err()
}

func (r *ExpenseRepository) SetBudget(ctx context.Context, user, category, limit int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO budgets (user_id, category_id, limit_amount) VALUES (?, ?, ?)
		ON CONFLICT (user_id, category_id) DO UPDATE SET limit_amount=excluded.limit_amount`, user, category, limit)
	return err
}

func (r *ExpenseRepository) DeleteBudget(ctx context.Context, user, category int64) error {
	return requireChanged(r.db.ExecContext(ctx, "DELETE FROM budgets WHERE user_id=? AND category_id=?", user, category))
}

func (r *ExpenseRepository) CreateRecurring(ctx context.Context, user int64, rule models.Recurring) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO recurring_expenses
		(user_id, category_id, amount, description, frequency, starts_on, next_on) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		user, rule.CategoryID, rule.Amount, rule.Description, rule.Frequency, rule.Start, rule.Start)
	return err
}

func (r *ExpenseRepository) Recurring(ctx context.Context, user int64) ([]models.Recurring, error) {
	return r.listRecurring(ctx, user, "")
}

func (r *ExpenseRepository) listRecurring(ctx context.Context, user int64, through string) ([]models.Recurring, error) {
	query := `SELECT r.id, r.amount, r.description, c.id, c.name, r.frequency, r.starts_on, r.next_on
		FROM recurring_expenses r JOIN categories c ON c.id=r.category_id WHERE r.user_id=?`
	args := []any{user}
	if through != "" {
		query += " AND r.next_on<=?"
		args = append(args, through)
	}
	rows, err := r.db.QueryContext(ctx, query+" ORDER BY r.next_on, r.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []models.Recurring
	for rows.Next() {
		var p models.Recurring
		if err := rows.Scan(&p.ID, &p.Amount, &p.Description, &p.CategoryID, &p.Category, &p.Frequency, &p.Start, &p.Date); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

func (r *ExpenseRepository) DeleteRecurring(ctx context.Context, user, id int64) error {
	return requireChanged(r.db.ExecContext(ctx, "DELETE FROM recurring_expenses WHERE user_id=? AND id=?", user, id))
}

func (r *ExpenseRepository) MaterializeRecurring(ctx context.Context, user int64, today string) error {
	plans, err := r.listRecurring(ctx, user, today)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		if err := r.materialize(ctx, user, plan, today); err != nil {
			return fmt.Errorf("повтор #%d: %w", plan.ID, err)
		}
	}
	return nil
}

func (r *ExpenseRepository) materialize(ctx context.Context, user int64, plan models.Recurring, today string) error {
	start, err := time.Parse(time.DateOnly, plan.Start)
	if err != nil {
		return err
	}
	next, err := time.Parse(time.DateOnly, plan.Date)
	if err != nil {
		return err
	}
	var dates []string
	for next.Format(time.DateOnly) <= today {
		dates = append(dates, next.Format(time.DateOnly))
		if plan.Frequency == "weekly" {
			next = next.AddDate(0, 0, 7)
			continue
		}
		first := time.Date(next.Year(), next.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		lastDay := first.AddDate(0, 1, -1).Day()
		next = first.AddDate(0, 0, min(start.Day(), lastDay)-1)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE recurring_expenses SET next_on=? WHERE id=? AND user_id=? AND next_on=?",
		next.Format(time.DateOnly), plan.ID, user, plan.Date)
	if err != nil {
		return err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return nil
	}
	// One statement per batch keeps remote SQL round trips bounded.
	for offset := 0; offset < len(dates); offset += 100 {
		batch := dates[offset:min(offset+100, len(dates))]
		query := "INSERT INTO expenses (user_id, category_id, amount, description, date, recurring_id) VALUES "
		args := make([]any, 0, len(batch)*6)
		for i, date := range batch {
			if i > 0 {
				query += ","
			}
			query += "(?,?,?,?,?,?)"
			args = append(args, user, plan.CategoryID, plan.Amount, plan.Description, date, plan.ID)
		}
		if _, err := tx.ExecContext(ctx, query+" ON CONFLICT DO NOTHING", args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
