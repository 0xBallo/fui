package domain

import "testing"

func TestReviveExhaustedRecurrence(t *testing.T) {
	rule, err := NewRecurrenceRule(1, RecurrenceMonths, 0)
	if err != nil {
		t.Fatal(err)
	}
	base := Recurrence{
		AccountID: 1, Amount: money(t, -1_000, "EUR"), Rule: rule,
		Start: date(t, 2026, 1, 15), End: date(t, 2026, 2, 15),
	}
	tests := []struct {
		name    string
		newEnd  Date
		want    Date
		oldEnd  Date
		current Date
	}{
		{name: "end removed", newEnd: Date{}, oldEnd: date(t, 2026, 2, 15), want: date(t, 2026, 3, 15)},
		{name: "end extended", newEnd: date(t, 2026, 6, 15), oldEnd: date(t, 2026, 2, 15), want: date(t, 2026, 3, 15)},
		{name: "end still too early", newEnd: date(t, 2026, 3, 1), oldEnd: date(t, 2026, 2, 15)},
		{name: "not exhausted", newEnd: Date{}, oldEnd: date(t, 2026, 2, 15), current: date(t, 2026, 2, 15), want: date(t, 2026, 2, 15)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			in.End, in.NextDate = tt.newEnd, tt.current
			got, err := Revive(in, tt.oldEnd)
			if err != nil {
				t.Fatal(err)
			}
			if got.NextDate != tt.want {
				t.Fatalf("NextDate = %v, want %v", got.NextDate, tt.want)
			}
			if _, err := NewRecurrence(got); err != nil {
				t.Fatalf("revived recurrence invalid: %v", err)
			}
		})
	}
}
