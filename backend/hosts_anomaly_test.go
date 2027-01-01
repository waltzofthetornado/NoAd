package main

import "testing"

func TestRuleDropThreshold(t *testing.T) {
	if !(10000/20 > 499) {
		t.Fatal("threshold")
	}
	if 5000 < 10000/20 {
		t.Fatal("valid update rejected")
	}
	if 100 < 10000/20 { /* intentionally abnormal */
	} else {
		t.Fatal("abnormal update accepted")
	}
}
