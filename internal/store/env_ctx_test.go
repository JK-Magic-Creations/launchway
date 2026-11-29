package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// A fake connection whose transactions run nothing and whose commit fails as the test says.
type fakeTx struct{ commit error }

func (fakeTx) Exec(string, ...any) (sql.Result, error) { return nil, nil }
func (fakeTx) Query(string, ...any) (*sql.Rows, error) { return nil, nil }
func (fakeTx) QueryRow(string, ...any) Row             { return nil }
func (t fakeTx) Commit() error                         { return t.commit }
func (fakeTx) Rollback() error                         { return nil }

type fakeConn struct{ commit error }

func (fakeConn) Exec(string, ...any) (sql.Result, error) { return nil, nil }
func (fakeConn) Query(string, ...any) (*sql.Rows, error) { return nil, nil }
func (fakeConn) QueryRow(string, ...any) Row             { return nil }
func (c fakeConn) Begin() (Tx, error)                    { return fakeTx{c.commit}, nil }

func TestACommitThatFailsAfterTheBoundIsNotSaidToHaveChangedNothing(t *testing.T) {
	sc := Scope{id: DefaultBaseID}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	e := &Env{DB: fakeConn{commit: errors.New("connection reset")}}
	// The context ends while the transaction runs; the commit then fails: the server may have committed.
	err := e.DoCtx(ctx, sc, false, func(*Q) error { cancel(); return nil })
	if !errors.Is(err, ErrOutcomeUnknown) || errors.Is(err, ErrTimedOut) {
		t.Errorf("a commit that failed after the bound: %v", err)
	}
	e = &Env{DB: fakeConn{commit: OutcomeUnknown(errors.New("eof"))}}
	if err := e.DoCtx(context.Background(), sc, false, func(*Q) error { return nil }); !errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("a commit marked as maybe run: %v", err)
	}
	// A transaction already rolled back by the context (database/sql's ErrTxDone) kept nothing.
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Minute)
	defer cancel2()
	e = &Env{DB: fakeConn{commit: sql.ErrTxDone}}
	if err := e.DoCtx(ctx2, sc, false, func(*Q) error { return nil }); !errors.Is(err, ErrTimedOut) || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("a commit of a rolled back transaction: %v", err)
	}
	live := errors.New("disk full")
	e = &Env{DB: fakeConn{commit: live}}
	if err := e.DoCtx(context.Background(), sc, false, func(*Q) error { return nil }); !errors.Is(err, live) || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("a commit that failed within the bound: %v", err)
	}
}
