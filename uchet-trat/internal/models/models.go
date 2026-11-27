package models

type Category struct {
	ID   int64
	Name string
}

type Expense struct {
	ID, Amount  int64
	CategoryID  int64
	Category    string
	Description string
	Date        string
}

type Filter struct {
	CategoryID int64
	From, To   string
}

type User struct {
	ID           int64
	Email        string
	PasswordHash []byte
}

type Total struct {
	Label      string `json:"label"`
	Amount     int64  `json:"amount_cents"`
	CategoryID int64  `json:"category_id,omitempty"`
}

type Budget struct {
	CategoryID int64
	Category   string
	Limit      int64
	Spent      int64
}

type Recurring struct {
	Expense
	Frequency string
	Start     string
}
