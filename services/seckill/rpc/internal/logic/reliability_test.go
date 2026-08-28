package logic

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestOutboxBackoffIsBounded(t *testing.T) {
	cases := []struct {
		attempts int
		want     time.Duration
	}{
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{4, 8 * time.Second},
		{6, 32 * time.Second},
		{20, 32 * time.Second},
	}
	for _, tc := range cases {
		if got := outboxBackoff(tc.attempts); got != tc.want {
			t.Fatalf("outboxBackoff(%d)=%s want %s", tc.attempts, got, tc.want)
		}
	}
}

func TestDuplicateDBErrorClassification(t *testing.T) {
	if !isDuplicateDBError(gorm.ErrDuplicatedKey) {
		t.Fatalf("gorm duplicated key must be classified as duplicate")
	}
	if !isDuplicateDBError(errors.New("Duplicate entry 'x' for key 'PRIMARY'")) {
		t.Fatal("mysql duplicate text must be classified as duplicate")
	}
	if isDuplicateDBError(errors.New("connection refused")) {
		t.Fatal("temporary connection error must not be classified as duplicate")
	}
}
