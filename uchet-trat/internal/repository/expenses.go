package repository

import (
	"context"
	"database/sql"
	"errors"

	"uchet-trat/internal/models"
)

const expenseSelect = `SELECT e.id, e.amount, e.description, e.date, c.id, c.name
	FROM expenses e JOIN categories c ON c.id=e.category_id WHERE e.user_id=?`

type scanner interface{ Scan(...any) error }

func scanExpense(row scanner) (e models.Expense, err error) {
	err = row.Scan(&e.ID, &e.Amount, &e.Description, &e.Date, &e.CategoryID, &e.Category)
	return e, err
}

func (r *ExpenseRepository) Categories(ctx context.Context) ([]models.Category, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, name FROM categories ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var categories []models.Category
	for rows.Next() {
		var c models.Category
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func (r *ExpenseRepository) Create(ctx context.Context, user int64, e models.Expense) error {
	_, err := r.db.ExecContext(ctx, "INSERT INTO expenses (user_id, category_id, amount, description, date) VALUES (?, ?, ?, ?, ?)",
		user, e.CategoryID, e.Amount, e.Description, e.Date)
	return err
}

func (r *ExpenseRepository) GetAll(ctx context.Context, user int64, f models.Filter) ([]models.Expense, error) {
	query := expenseSelect
	args := []any{user}
	if f.CategoryID != 0 {
		query += " AND e.category_id=?"
		args = append(args, f.CategoryID)
	}
	if f.From != "" {
		query += " AND e.date>=?"
		args = append(args, f.From)
	}
	if f.To != "" {
		query += " AND e.date<=?"
		args = append(args, f.To)
	}
	rows, err := r.db.QueryContext(ctx, query+" ORDER BY e.date DESC, e.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var expenses []models.Expense
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}

func (r *ExpenseRepository) GetByID(ctx context.Context, user, id int64) (models.Expense, error) {
	e, err := scanExpense(r.db.QueryRowContext(ctx, expenseSelect+" AND e.id=?", user, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return e, err
}

func (r *ExpenseRepository) Update(ctx context.Context, user int64, e models.Expense) error {
	return requireChanged(r.db.ExecContext(ctx, "UPDATE expenses SET category_id=?, amount=?, description=?, date=? WHERE user_id=? AND id=?",
		e.CategoryID, e.Amount, e.Description, e.Date, user, e.ID))
}

func (r *ExpenseRepository) Delete(ctx context.Context, user, id int64) error {
	return requireChanged(r.db.ExecContext(ctx, "DELETE FROM expenses WHERE user_id=? AND id=?", user, id))
}

func (r *ExpenseRepository) ByCategory(ctx context.Context, user int64, from, to string) ([]models.Total, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id, c.name, SUM(e.amount) AS total
		FROM expenses e JOIN categories c ON c.id=e.category_id
		WHERE e.user_id=? AND e.date BETWEEN ? AND ?
		GROUP BY c.id, c.name ORDER BY total DESC, c.id`, user, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := []models.Total{}
	for rows.Next() {
		var t models.Total
		if err := rows.Scan(&t.CategoryID, &t.Label, &t.Amount); err != nil {
			return nil, err
		}
		totals = append(totals, t)
	}
	return totals, rows.Err()
}

func (r *ExpenseRepository) ByMonth(ctx context.Context, user int64, from, to string) ([]models.Total, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT substr(date, 6, 2), SUM(amount) FROM expenses
		WHERE user_id=? AND date BETWEEN ? AND ? GROUP BY substr(date, 6, 2)`, user, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := make([]models.Total, 12)
	for i, name := range []string{"Январь", "Февраль", "Март", "Апрель", "Май", "Июнь", "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"} {
		totals[i].Label = name
	}
	for rows.Next() {
		var month int
		var amount int64
		if err := rows.Scan(&month, &amount); err != nil {
			return nil, err
		}
		totals[month-1].Amount = amount
	}
	return totals, rows.Err()
}
