package version

import "testing"

func TestCompare(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"0.26.38", "0.26.39", -1},
		{"0.26.39", "v0.26.39", 0},
		{"0.27.0", "0.26.39", 1},
		{"0.26.4", "0.26.39", -1},
		{"0.26.100", "0.26.99", 1},
		{"1.0", "0.99.99", 1},
		{"1.0", "1.0.0", 0},
		{"v1.2.3", "1.2.3", 0},
		{"V1.2.3", "1.2.3", 0},
		{" 1.2.3 ", "1.2.3", 0},
		{"0.27.0-rc1", "0.27.0", -1},
		{"0.27.0", "0.27.0-rc1", 1},
		{"0.27.0-rc1", "0.27.0-rc2", -1},
		{"0.27.0-rc1", "0.26.39", 1},
		{"", "0.0.1", -1},
		{"", "", 0},
		{"abc", "0.0.0", 0},
	}
	for _, tt := range tests {
		if got := Compare(tt.a, tt.b); got != tt.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
		if got := Compare(tt.b, tt.a); got != -tt.want {
			t.Errorf("Compare(%q, %q) = %d, want %d (antisymmetry)", tt.b, tt.a, got, -tt.want)
		}
	}
}
