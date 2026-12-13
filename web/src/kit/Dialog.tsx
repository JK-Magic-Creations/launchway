import { type ReactNode, useId } from "react";

/** show opens the dialog as a modal when it is drawn, and closes it when it is taken away. */
function show(d: HTMLDialogElement): () => void {
  d.showModal();
  return () => d.close();
}

/** Dialog is a modal question: the rest of the page cannot be reached until it is answered, the focus moves into it and is
 * kept there, and Escape answers "close". It is the browser's own modal dialog, so it is announced as one. */
export function Dialog({
  title,
  children,
  onClose,
}: {
  readonly title: string;
  readonly children: ReactNode;
  readonly onClose: () => void;
}) {
  const titleId = useId();
  return (
    <dialog
      ref={show}
      className="dialog"
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <h2 id={titleId}>{title}</h2>
      {children}
    </dialog>
  );
}
