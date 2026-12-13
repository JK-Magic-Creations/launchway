/** Loading stands where something is being read from the server. It is announced once, politely. */
export function Loading({ what }: { readonly what: string }) {
  return (
    <div className="state loading" role="status" aria-live="polite">
      <span className="spinner" aria-hidden="true" />
      <span>Reading {what}…</span>
    </div>
  );
}
