import { terms } from "../terms";
import { measures, type DeliveryLike, type Measure } from "../pages/home/dora";

const ARROW = { better: "↑", worse: "↓", same: "→", "": "" } as const;

function Tile({ m, days }: { m: Measure; days: number }) {
  const id = `dora-${m.id}`;
  return (
    <div className="dora-t" role="group" aria-labelledby={id}>
      <div className="dora-h">
        <span id={id} className="wmuted">{terms().say(m.label)}</span>
        <button type="button" className="dora-i" aria-label={`How ${terms().say(m.label).toLowerCase()} is measured`} title={terms().say(m.how)}>i</button>
      </div>
      {m.missing ? <div className="wempty">{m.missing}</div> : (
        <>
          <div className="wbig">{m.value}<span className="wmuted"> {m.unit}</span></div>
          <div className="dora-r">
            <span className={`vchip ${m.rating === "Elite" || m.rating === "High" ? "ok" : m.rating === "Medium" ? "warn" : "bad"}`}>{m.rating}</span>
            {m.trend && <span className="wmuted" title={`Against the ${days} days before`}>{ARROW[m.trend]} {m.trend === "same" ? "about the same" : m.trend}</span>}
          </div>
        </>
      )}
    </div>
  );
}

/** The four DORA measures: each a big number with its unit, a rating, a trend against the period before and a note on how it
 * is measured. Where there is nothing to measure the tile says so instead of vanishing. Used on Home and on a Project's page. */
export function DoraPanel({ d, prev, days, linkedFailureRate }: { d: DeliveryLike | null | undefined; prev?: DeliveryLike | null; days: number; linkedFailureRate?: number }) {
  return (
    <>
      <div className="dora">{measures(d, prev, linkedFailureRate).map((m) => <Tile key={m.id} m={m} days={days} />)}</div>
      {d?.scope && <p className="wmuted">Launches to {d.scope === "production" ? "protected (production) environments" : "all environments (none is protected)"}.</p>}
    </>
  );
}
