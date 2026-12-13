import { Component, type ReactNode } from "react";

type Props = { readonly fallback: (error: unknown) => ReactNode; readonly children: ReactNode };
type State = { readonly error: unknown };

/** ErrorBoundary shows the fallback in place of its children when drawing them fails, instead of an empty window. */
export class ErrorBoundary extends Component<Props, State> {
  override state: State = { error: null };

  static getDerivedStateFromError(error: unknown): State {
    return { error: error ?? new Error("unknown failure") };
  }

  override render(): ReactNode {
    return this.state.error === null ? this.props.children : this.props.fallback(this.state.error);
  }
}
