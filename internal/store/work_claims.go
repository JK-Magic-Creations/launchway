package store

// ExpiredClaim is a claim whose lease has run out.
type ExpiredClaim struct{ Item, Agent string }

// MaxExpiredClaims bounds how many expired claims one sweep takes; the rest go in the next sweep.
const MaxExpiredClaims = 1000

// ExpiredClaims lists the claims on this Organization's items whose lease ran out before now. The claims table has no
// Organization of its own yet, so the claim is joined to its item, which has: another Organization's expired claim is not
// listed, and its own sweep finds it.
func (w *WorkTx) ExpiredClaims(now int64) (out []ExpiredClaim, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT c.item_id, c.agent FROM work_claims c JOIN work_items i ON i.id = c.item_id
			WHERE i.base_id = ? AND c.lease_until < ? ORDER BY c.lease_until, c.item_id LIMIT ?`, []any{q.Base(), now, MaxExpiredClaims + 1}, func(r Row) error {
			var x ExpiredClaim
			if err := r.Scan(&x.Item, &x.Agent); err != nil {
				return err
			}
			out = append(out, x)
			return nil
		})
	})
	if len(out) > MaxExpiredClaims {
		out, more = out[:MaxExpiredClaims], true
	}
	return out, more, err
}
