package semantic

import "fmt"

// Error — семантическая ошибка с позицией в исходном тексте (если она известна).
type Error struct {
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Message string `json:"message"`
}

func (e Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%d:%d: semantic error: %s", e.Line, e.Column, e.Message)
	}
	return "semantic error: " + e.Message
}
