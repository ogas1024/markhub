package domain_test

import (
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

func TestParseCronAndNext(t *testing.T) {
	t.Parallel()

	cst := time.FixedZone("Asia/Shanghai", 8*3600)

	cases := []struct {
		name  string
		expr  string
		after time.Time
		want  time.Time
	}{
		{
			name:  "default daily 4am same day",
			expr:  "0 4 * * *",
			after: time.Date(2026, 12, 23, 3, 59, 30, 0, cst),
			want:  time.Date(2026, 12, 23, 4, 0, 0, 0, cst),
		},
		{
			name:  "default daily 4am next day when already at 4:00",
			expr:  "0 4 * * *",
			after: time.Date(2026, 12, 23, 4, 0, 0, 0, cst),
			want:  time.Date(2026, 12, 24, 4, 0, 0, 0, cst),
		},
		{
			name:  "every 15 minutes",
			expr:  "*/15 * * * *",
			after: time.Date(2026, 12, 23, 10, 14, 59, 0, time.UTC),
			want:  time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC),
		},
		{
			name:  "weekday sunday as 7",
			expr:  "30 2 * * 7",
			after: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),  // Wednesday
			want:  time.Date(2026, 12, 27, 2, 30, 0, 0, time.UTC), // Sunday
		},
		{
			name:  "preset @daily",
			expr:  "@daily",
			after: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
			want:  time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		},
		{
			name:  "range with step and list",
			expr:  "5,10-20/5 8 * * 1-5",
			after: time.Date(2026, 12, 23, 8, 5, 0, 0, time.UTC), // Wednesday
			want:  time.Date(2026, 12, 23, 8, 10, 0, 0, time.UTC),
		},
		{
			name:  "dom and dow both restricted uses OR semantics",
			expr:  "0 0 15 * 0",
			after: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), // Sunday Dec 13 -> next match is Tue Dec 15 (DOM)
			want:  time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sched, err := domain.ParseCron(tc.expr)
			if err != nil {
				t.Fatalf("ParseCron(%q) unexpected error: %v", tc.expr, err)
			}
			got, ok := sched.Next(tc.after)
			if !ok {
				t.Fatalf("Next(%v) returned ok=false", tc.after)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("Next(%v) = %v, want %v", tc.after, got, tc.want)
			}
		})
	}
}

func TestParseCronRejectsInvalid(t *testing.T) {
	t.Parallel()

	invalid := []string{
		"",
		"* * * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * 32 * *",
		"* * * 13 *",
		"* * * * 8",
		"*/0 * * * *",
		"10-5 * * * *",
		"0 0 31 2 *", // Feb 31 never exists
		"abc * * * *",
	}
	for _, expr := range invalid {
		if _, err := domain.ParseCron(expr); err == nil {
			t.Errorf("ParseCron(%q) expected error, got nil", expr)
		}
	}
}
