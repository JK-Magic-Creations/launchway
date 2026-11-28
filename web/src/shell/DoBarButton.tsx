import { Icon } from "../kit/Icon";

/** DoBarButton is the field in the top bar. It opens the Do bar overlay; the slash key does too. */
export function DoBarButton({ onOpen }: { onOpen: () => void }) {
  return (
    <button type="button" className="dobar" onClick={onOpen} aria-label="Search or jump to… Ctrl K" aria-keyshortcuts="Control+K Meta+K /">
      <Icon name="search" />
      <span className="t">Search or jump to…</span>
      <kbd>Ctrl K</kbd>
    </button>
  );
}
