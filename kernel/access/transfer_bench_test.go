package access_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// BenchmarkARunningTransferAsksWhetherItMayGoOn times the question a running Git transfer asks twice a second: for a member (a session or
// an SSH key), for a token this server read a moment ago, and for a token it read long ago, as that of a long clone is.
//
//	go test -run '^$' -bench ARunningTransferAsks -benchtime 1000x ./kernel/access/
func BenchmarkARunningTransferAsksWhetherItMayGoOn(b *testing.B) {
	tw := newTokenWorld(b, "acme")
	tw.a.run()
	tw.w.tick(tw.a)
	org := tw.scope.Organization()
	m := tw.mint(b, tw.a, tw.member, "viewer", access.PersonalLife)
	for _, c := range []struct {
		name  string
		via   string
		ref   uuid.UUID
		fresh bool
	}{{"a-member", entry.ViaSession, uuid.New(), false}, {"a-token-just-read", entry.ViaToken, m.ID, true}, {"a-token-read-long-ago", entry.ViaToken, m.ID, false}} {
		b.Run(c.name, func(b *testing.B) {
			tw.a.svc.ForgetTokensForTest()
			if c.fresh {
				if _, err := tw.a.svc.VerifyTokenForTest(b.Context(), m.Text); err != nil {
					b.Fatal(err)
				}
			}
			ask := api.AuthzRequest{Principal: api.Principal{ID: tw.member.ID, Kind: entry.ActorPerson, Via: c.via, TokenRef: c.ref, Organization: org.ID().String()},
				OperationID: "gitTransport", Permission: "member.read", Organization: org}
			b.ResetTimer()
			for range b.N {
				if err := tw.a.svc.Authorize(b.Context(), ask); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
