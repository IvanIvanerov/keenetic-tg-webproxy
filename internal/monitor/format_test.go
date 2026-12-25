package monitor

import "testing"

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{10 * 1024, "10 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{5.5 * 1024 * 1024 * 1024, "5.5 GiB"},
	}
	for _, tc := range cases {
		if got := HumanBytes(tc.in); got != tc.want {
			t.Errorf("HumanBytes(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := HumanRate(2048); got != "2.0 KiB/s" {
		t.Errorf("HumanRate = %q", got)
	}
	if got := HumanRate(0); got != "0 B/s" {
		t.Errorf("HumanRate(0) = %q", got)
	}
}

func TestHumanDuration(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0s"},
		{59.9, "59s"},
		{60, "1m00s"},
		{192, "3m12s"},
		{3600, "1h00m"},
		{7320, "2h02m"},
		{90000, "1d01h"},
	}
	for _, tc := range cases {
		if got := HumanDuration(tc.in); got != tc.want {
			t.Errorf("HumanDuration(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
