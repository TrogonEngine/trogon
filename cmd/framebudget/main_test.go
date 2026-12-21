package main

import (
	"testing"
	"time"
)

func TestDistribution(t *testing.T) {
	samples := make([]time.Duration, 100)
	for i := range samples {
		samples[i] = time.Duration(100-i) * time.Millisecond
	}
	m := distribution(samples, 95*time.Millisecond)
	if m.MedianMS != 50.5 || m.P95MS != 95 || m.P99MS != 99 || m.MaximumMS != 100 || m.OverBudget != 5 {
		t.Fatal(m)
	}
	if v := distribution(samples[:3], time.Millisecond); v.MedianMS != 2 || v.P99MS != 3 {
		t.Fatal(v)
	}
}
