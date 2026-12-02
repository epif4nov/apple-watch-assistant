package model

type Task struct {
	ID             string  `json:"id"`
	ConversationID string  `json:"conversation_id"`
	Mode           string  `json:"mode"`
	Model          string  `json:"model"`
	Question       string  `json:"question"`
	Answer         string  `json:"answer,omitempty"`
	Status         string  `json:"status"`
	Error          string  `json:"error,omitempty"`
	Attempts       int     `json:"attempts"`
	InputTokens    int     `json:"input_tokens"`
	OutputTokens   int     `json:"output_tokens"`
	CostUSD        float64 `json:"cost_usd"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}
