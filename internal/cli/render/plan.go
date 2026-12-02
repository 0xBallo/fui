package render

import (
	"io"

	"github.com/0xballo/fui/internal/app"
)

// ChangeDTO is the --json shape of one planned change.
type ChangeDTO struct {
	Op      string         `json:"op"`
	Entity  string         `json:"entity"`
	Summary string         `json:"summary"`
	Fields  map[string]any `json:"fields,omitempty"`
}

// PlanDTO is the --json shape of a Plan, printed for --dry-run or before a confirmation prompt.
type PlanDTO struct {
	Changes []ChangeDTO `json:"changes"`
	Bulk    bool        `json:"bulk"`
	// Notices lists side effects such as an implicitly created payee.
	Notices []string `json:"notices,omitempty"`
}

func planDTO(p app.Plan) PlanDTO {
	out := PlanDTO{Bulk: p.Bulk, Notices: p.Notices, Changes: make([]ChangeDTO, len(p.Changes))}
	for i, c := range p.Changes {
		out.Changes[i] = ChangeDTO{Op: string(c.Op), Entity: c.Entity, Summary: c.Summary, Fields: c.Fields}
	}
	return out
}

func planRows(p app.Plan) Rows {
	t := Rows{Header: []string{"OP", "ENTITY", "SUMMARY"}}
	for _, c := range p.Changes {
		t.Body = append(t.Body, []string{string(c.Op), c.Entity, c.Summary})
	}
	return t
}

// WritePlan renders a Plan: every format lists each change. It carries no "needs --yes" note: the
// plan is shown for --dry-run (nothing will be asked or written) and by the confirmation prompt,
// which asks the question itself.
func WritePlan(w io.Writer, f Format, p app.Plan) error {
	if f == JSON {
		return WriteJSON(w, planDTO(p))
	}
	if f == CSV {
		return WriteCSV(w, planRows(p))
	}
	return WriteTable(w, planRows(p), false)
}
