CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    password_hash BLOB NOT NULL
);

CREATE TABLE IF NOT EXISTS categories (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

INSERT INTO categories (id, name) VALUES
    (1, 'Продукты'),
    (2, 'Транспорт'),
    (3, 'Жильё'),
    (4, 'Развлечения'),
    (5, 'Здоровье'),
    (6, 'Покупки'),
    (7, 'Кафе'),
    (8, 'Другое')
ON CONFLICT(id) DO NOTHING;

CREATE TABLE IF NOT EXISTS expenses (
    id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    amount INTEGER NOT NULL CHECK(amount BETWEEN 1 AND 999999999),
    description TEXT NOT NULL CHECK(length(description) BETWEEN 1 AND 160),
    date TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS expenses_user_date ON expenses(user_id, date DESC, id DESC);
CREATE INDEX IF NOT EXISTS expenses_user_category_date ON expenses(user_id, category_id, date);

CREATE TABLE IF NOT EXISTS sessions (
    session_id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS sessions_expiration ON sessions(expires_at);
