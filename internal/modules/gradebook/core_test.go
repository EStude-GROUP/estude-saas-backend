package gradebook

import (
	"math"
	"testing"
)

func TestDecimalScoreNormalizationAndZero(t *testing.T) {
	for _, tc := range []struct{ score, max, target, want float64 }{{0, 100, 10, 0}, {83.75, 100, 10, 8.38}, {7.125, 10, 10, 7.13}, {2, 3, 10, 6.67}, {10, 10, 10, 10}} {
		got, e := Normalize(tc.score, tc.max, tc.target)
		if e != nil || got != tc.want {
			t.Fatalf("%v: %v %v", tc, got, e)
		}
	}
	for _, tc := range []struct{ s, m float64 }{{-1, 10}, {11, 10}, {1, 0}, {math.NaN(), 10}, {math.Inf(1), 10}} {
		if _, e := Normalize(tc.s, tc.m, 10); e == nil {
			t.Fatal("invalid score accepted", tc)
		}
	}
}
