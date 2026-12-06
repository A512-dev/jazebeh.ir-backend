package utils

import (
	"testing"
	"time"
)

func TestGregorianToJalaliDate(t *testing.T) {
	loc := time.FixedZone("Asia/Tehran", 3*3600+30*60)
	tests := []struct {
		name string
		date time.Time
		want string
	}{
		{name: "end of common year", date: time.Date(2024, time.March, 19, 12, 0, 0, 0, loc), want: "1402-12-29"},
		{name: "end of leap year", date: time.Date(2025, time.March, 20, 12, 0, 0, 0, loc), want: "1403-12-30"},
		{name: "day after leap year", date: time.Date(2025, time.March, 21, 12, 0, 0, 0, loc), want: "1404-01-01"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := GregorianToJalaliDate(test.date); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}
