import { useRead } from "../app/useRead.ts";
import type { Portfolio } from "./model.ts";
import { projectsSource } from "./source.ts";

const nothing = (): Promise<Portfolio | null> => Promise.resolve(null);

/** usePortfolio reads everything the Projects pages show, once; it is null when this build has no source for it. */
export function usePortfolio() {
  const source = projectsSource();
  return { read: useRead(source === null ? nothing : source.portfolio), hasSource: source !== null };
}
