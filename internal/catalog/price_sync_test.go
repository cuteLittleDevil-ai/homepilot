package catalog

import "testing"

func TestIsPriceAnomaly(t *testing.T) {
	i64 := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		prev *int64
		next *int64
		want bool
	}{
		{"first_price", nil, i64(12900), false},
		{"normal_drop", i64(12900), i64(9900), false},
		{"normal_rise", i64(12900), i64(15900), false},
		{"boundary_half", i64(10000), i64(5000), false},
		{"sharp_drop", i64(10000), i64(4999), true},
		{"boundary_double", i64(10000), i64(20000), false},
		{"sharp_rise", i64(10000), i64(20001), true},
		{"missing_price", i64(10000), nil, true},
		{"both_nil", nil, nil, false},
		{"zero_to_paid", i64(0), i64(9900), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := IsPriceAnomaly(tc.prev, tc.next)
			if got != tc.want {
				t.Fatalf("IsPriceAnomaly(%v, %v) = %v, want %v", tc.prev, tc.next, got, tc.want)
			}
		})
	}
}
