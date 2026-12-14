package db

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

func TestIsExpectedRollbackError(t *testing.T) {
	testCases := []struct {
		name   string
		err    error
		expect bool
	}{
		{
			name:   "nil error is expected",
			err:    nil,
			expect: true,
		},
		{
			name:   "transaction already closed is expected",
			err:    pgx.ErrTxClosed,
			expect: true,
		},
		{
			name:   "connection already closed is expected",
			err:    fmt.Errorf("failed to deallocate cached statement(s): conn closed"),
			expect: true,
		},
		{
			name:   "context canceled is expected",
			err:    context.Canceled,
			expect: true,
		},
		{
			name:   "context deadline exceeded is expected",
			err:    context.DeadlineExceeded,
			expect: true,
		},
		{
			name:   "wrapped context canceled is expected",
			err:    fmt.Errorf("rollback failed: %w", context.Canceled),
			expect: true,
		},
		{
			name:   "a genuine rollback failure is not expected",
			err:    fmt.Errorf("connection reset by peer"),
			expect: false,
		},
		{
			name:   "an uncoded TharsisError is not expected",
			err:    errors.New("boom"),
			expect: false,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expect, isExpectedRollbackError(test.err))
		})
	}
}
