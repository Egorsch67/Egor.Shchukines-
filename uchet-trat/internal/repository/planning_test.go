package repository

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"uchet-trat/internal/models"
)

func TestRecurringMonthEndAndConcurrentReads(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "recurring.db")
	r, err := Open(ctx, db, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	second, err := Open(ctx, db, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := r.CreateUser(ctx, "test@example.test", []byte("test fixture")); err != nil {
		t.Fatal(err)
	}
	u, err := r.FindUser(ctx, "test@example.test")
	if err != nil {
		t.Fatal(err)
	}
	rule := models.Recurring{
		Expense:   models.Expense{CategoryID: 3, Amount: 1234, Description: "Месячная подписка"},
		Frequency: "monthly", Start: "2024-01-31",
	}
	if err := r.CreateRecurring(ctx, u.ID, rule); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, repo := range []*ExpenseRepository{r, second} {
		wg.Go(func() {
			if err := repo.MaterializeRecurring(ctx, u.ID, "2024-04-30"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	expenses, err := r.GetAll(ctx, u.ID, models.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var dates []string
	for _, item := range expenses {
		dates = append(dates, item.Date)
	}
	if want := []string{"2024-04-30", "2024-03-31", "2024-02-29", "2024-01-31"}; !slices.Equal(dates, want) {
		t.Fatalf("occurrences=%v, want %v", dates, want)
	}
}
