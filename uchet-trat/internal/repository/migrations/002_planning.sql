CREATE TABLE IF NOT EXISTS budgets (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    limit_amount INTEGER NOT NULL CHECK(limit_amount BETWEEN 1 AND 999999999),
    PRIMARY KEY (user_id, category_id)
);

CREATE TABLE IF NOT EXISTS recurring_expenses (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    amount INTEGER NOT NULL CHECK(amount BETWEEN 1 AND 999999999),
    description TEXT NOT NULL CHECK(length(description) BETWEEN 1 AND 160),
    frequency TEXT NOT NULL CHECK(frequency IN ('weekly', 'monthly')),
    starts_on TEXT NOT NULL,
    next_on TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS recurring_user_next ON recurring_expenses(user_id, next_on);

ALTER TABLE expenses ADD COLUMN recurring_id INTEGER;
CREATE UNIQUE INDEX IF NOT EXISTS expenses_occurrence ON expenses(recurring_id, date)
    WHERE recurring_id IS NOT NULL;
