package stations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func TestAModuleCanAskWhetherAPoolOfItsOrganizationExists(t *testing.T) {
	f := newUnitFixture(t)
	units := f.units()
	for _, c := range []struct {
		name string
		org  func() bool
		pool uuid.UUID
		want bool
	}{
		{"a pool of the Organization", func() bool { return true }, f.pool, true},
		{"a pool that was never made", func() bool { return true }, uuid.New(), false},
		{"the pool of another Organization", func() bool { return false }, f.pool, false},
	} {
		scope := f.acme
		if !c.org() {
			scope = f.globex
		}
		var got bool
		f.must(scope, func(ctx context.Context, u *work.Unit) (err error) {
			got, err = units.PoolExistsIn(ctx, u, c.pool)
			return err
		})
		if got != c.want {
			t.Errorf("%s: exists is %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnotherCheckOfPoolsCanBeGiven(t *testing.T) {
	f := newUnitFixture(t)
	never := f.units().WithPools(func(context.Context, *work.Unit, uuid.UUID) (bool, error) { return false, nil })
	var got bool
	f.must(f.acme, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = never.PoolExistsIn(ctx, u, f.pool)
		return err
	})
	if got {
		t.Error("the given check was not the one that ran")
	}
	if _, err := (*stations.Units)(nil).PoolExistsIn(t.Context(), nil, f.pool); !errors.Is(err, stations.ErrConfig) {
		t.Errorf("no units: %v, want ErrConfig", err)
	}
}
